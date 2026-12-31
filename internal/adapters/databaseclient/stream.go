package databaseclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// EachMove hands do every spec.Moved of the program's stream, one at a time
// and in its order, whatever table it names, until ctx ends. do is the one
// place that hears them, so it holds what a move may change: what was read,
// and the Queue of the writes no database has confirmed.
//
// Each time the stream opens, the first time and after every break, do is
// first told to read each of projects again, a Moved of Table "": "" is the
// machine's, as in the stream. A program that was started again has opened
// nothing yet, so its own stream can't name them. A restore made while the
// stream was broken is told as that alone where the program was started again
// since: spec.MovedReplaced comes only from the one that restored.
//
// A program that gives no answer is asked again for as long as ctx lasts, and
// is started only by Up. Any other error ends it, and is answered. The program does
// not rest while its stream is read.
func (p *Program) EachMove(ctx context.Context, projects func() []string, do func(spec.Moved)) error {
	var at spec.StreamCursor
	wait := retryFirst
	for {
		moves, err := p.follow(ctx, at)
		if err != nil && !errors.Is(err, ErrNoAnswer) {
			return err
		}
		if err == nil {
			for _, project := range projects() {
				do(spec.Moved{Project: project, Cursor: at})
			}
			for m, ok := moves.next(); ok; m, ok = moves.next() {
				do(m)
				at, wait = m.Cursor, retryFirst
			}
			moves.close()
		}
		if ctx.Err() == nil {
			_ = p.up(ctx, nil) //nolint:errcheck // who sets Up says why it could not be had, and it is asked again below
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		wait = min(2*wait, retryMost)
	}
}

// moves is the program's stream, open.
type moves struct {
	lines *json.Decoder
	close func()
}

// next is the stream's next move, and false once it has ended.
func (s moves) next() (m spec.Moved, ok bool) {
	err := s.lines.Decode(&m)
	return m, err == nil
}

// follow opens the stream after after, whose first line is waited for as long
// as the program's health is.
func (p *Program) follow(ctx context.Context, after spec.StreamCursor) (moves, error) {
	next, err := p.transport()
	if err != nil {
		return moves{}, err
	}
	path := spec.DatabaseStreamPath
	if after != (spec.StreamCursor{}) {
		path += "?" + url.Values{"run": {after.Run}, "seq": {strconv.FormatInt(after.Seq, 10)}}.Encode()
	}
	open, end := context.WithCancel(ctx)
	late := time.AfterFunc(healthWait, end)
	req, err := request(open, http.MethodGet, path, nil)
	if err != nil {
		end()
		return moves{}, err
	}
	resp, err := next.RoundTrip(req)
	if err != nil {
		end()
		return moves{}, unanswered(ctx, err)
	}
	letGo := func() {
		end()
		_ = resp.Body.Close() //nolint:errcheck // the stream is let go; a close that fails loses nothing
	}
	lines := json.NewDecoder(resp.Body)
	err = opened(ctx, resp, lines)
	if err == nil && !late.Stop() {
		err = fmt.Errorf("%w: its stream did not open within %s", ErrNoAnswer, healthWait)
	}
	if err != nil {
		letGo()
		return moves{}, err
	}
	return moves{lines: lines, close: letGo}, nil
}

// opened reads the stream's first line off lines, resp's body, or why there
// is none: a program that is stopping gave no answer.
func opened(ctx context.Context, resp *http.Response, lines *json.Decoder) error {
	if resp.StatusCode != http.StatusOK {
		b, err := io.ReadAll(io.LimitReader(resp.Body, maxRecord))
		if err != nil {
			return unanswered(ctx, err)
		}
		if err = refusal(resp, b); resp.StatusCode == http.StatusServiceUnavailable {
			return fmt.Errorf("%w: %w", ErrNoAnswer, err)
		}
		return err
	}
	var open spec.DatabaseStreamOpen
	err := lines.Decode(&open)
	if bad := (*json.SyntaxError)(nil); errors.As(err, &bad) || (err == nil && open.Version == 0) {
		return errors.New("skein-database's stream does not begin with the version of its messages, so it can't be read")
	}
	if err != nil {
		return unanswered(ctx, err)
	}
	return nil
}
