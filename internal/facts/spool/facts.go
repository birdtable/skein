package spool

// The spool's facts for the index: each hook event an
// events row, read on from the index's offset in each day's file, so a
// process reads only the lines written since the last one.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/lines"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Store keeps what the reader read between processes: the index's
// Feeder, as the transcripts' and the ledger's is.
type Store interface {
	Resume(ctx context.Context, id fact.FileID) (fact.Held, bool, error)
	Note(id fact.FileID, path string, from, to int64, state []byte, f fact.Facts)
}

// StateVersion is the reader's state's shape: another is read again from
// the day's start, which writes nothing twice.
const StateVersion = 1

// dayState is what the reader keeps of a day: only whether it was read
// closed, compressed, to its end, so a closed day is never opened again.
type dayState struct {
	V      int  `json:"v"`
	Closed bool `json:"closed,omitempty"`
}

// Days are the day files in dir, a project's spool folder, oldest first:
// each day's plain file, or its closed and compressed one where no plain
// one is left. No folder is none.
func Days(dir string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		n := e.Name()
		day := dayOf(n)
		if _, err := time.Parse(time.DateOnly, day); err != nil || day == n || e.IsDir() {
			continue
		}
		if strings.HasSuffix(n, ".gz") && slices.ContainsFunc(ents, func(o os.DirEntry) bool { return o.Name() == day+".jsonl" }) {
			continue // being closed: the plain file is the day still
		}
		out = append(out, filepath.Join(dir, n))
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(dayOf(a), dayOf(b)) })
	return out, nil
}

func dayOf(path string) string {
	return strings.TrimSuffix(strings.TrimSuffix(filepath.Base(path), ".gz"), ".jsonl")
}

// IDOf is a day as the index keys it: by its folder and date, so the day
// plain and the day closed into .gz are one source, whose offsets are the
// plain file's bytes either way; head is its first bytes, uncompressed.
func IDOf(dir, day string, size int64, head []byte) fact.FileID {
	return fact.Named(fact.SourceSpool, filepath.Join(dir, day), size, head)
}

// Feed reads each day in dir from since on, from where store holds it, and
// notes what its new whole lines say. A day before since is past the
// index's keep and is not read.
func Feed(ctx context.Context, store Store, dir string, since time.Time) error {
	days, err := Days(dir)
	if err != nil {
		return err
	}
	cut := since.UTC().Format(time.DateOnly)
	for _, path := range days {
		if dayOf(path) < cut {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := feedDay(ctx, store, dir, path); err != nil {
			return err
		}
	}
	return nil
}

// AtEnd is whether store holds every day in dir from since on to its end,
// a plain day to its size and a closed one read closed, and how many days
// there are from since on. A day store does not hold, or holds short of
// its end, is not, so a reader of what store holds knows it has every
// event the hooks wrote. An empty day has nothing to hold.
func AtEnd(ctx context.Context, store Store, dir string, since time.Time) (bool, int, error) {
	days, err := Days(dir)
	if err != nil {
		return false, 0, err
	}
	cut := since.UTC().Format(time.DateOnly)
	n := 0
	for _, path := range days {
		if dayOf(path) < cut {
			continue
		}
		n++
		if ok, err := dayAtEnd(ctx, store, dir, path); err != nil || !ok {
			return false, n, err
		}
	}
	return true, n, nil
}

func dayAtEnd(ctx context.Context, store Store, dir, path string) (bool, error) {
	f, err := os.Open(path) //nolint:gosec // skein's own state folder
	if errors.Is(err, os.ErrNotExist) {
		return false, nil // closed since it was listed: read it again
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	closed := strings.HasSuffix(path, ".gz")
	var src io.Reader = f
	size := int64(0)
	if closed {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return false, err
		}
		src = gz
	} else {
		st, err := f.Stat()
		if err != nil {
			return false, err
		}
		size = st.Size()
	}
	head := make([]byte, fact.HeadMax)
	n, err := io.ReadFull(src, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, err
	}
	if n == 0 {
		return true, nil
	}
	h, ok, err := store.Resume(ctx, IDOf(dir, dayOf(path), size, head[:n]))
	if err != nil {
		return false, err // the index could not be read: unread, never behind
	}
	var s dayState
	if !ok || json.Unmarshal(h.State, &s) != nil || s.V != StateVersion {
		return false, nil
	}
	return s.Closed || (!closed && h.Offset == size), nil
}

func feedDay(ctx context.Context, store Store, dir, path string) error {
	f, err := os.Open(path) //nolint:gosec // skein's own state folder
	if errors.Is(err, os.ErrNotExist) {
		return nil // closed or let go since it was listed
	}
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	closed := strings.HasSuffix(path, ".gz")
	var src io.Reader = f
	size := int64(-1)
	if closed {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		src = gz
	} else {
		st, err := f.Stat()
		if err != nil {
			return err
		}
		size = st.Size()
	}
	br := bufio.NewReaderSize(src, 2*MaxLine+1)
	head, err := br.Peek(fact.HeadMax)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return err
	}
	if len(head) == 0 {
		return nil
	}
	id := IDOf(dir, dayOf(path), max(size, 0), head)
	from := int64(0)
	h, ok, err := store.Resume(ctx, id)
	if err != nil {
		return err // the index could not be read: nothing is read again from 0
	}
	if ok {
		var s dayState
		if json.Unmarshal(h.State, &s) == nil && s.V == StateVersion && (size < 0 || h.Offset <= size) {
			if s.Closed {
				return nil
			}
			from = h.Offset
		}
	}
	if from == size {
		return nil
	}
	if _, err := io.CopyN(io.Discard, br, from); err != nil {
		if errors.Is(err, io.EOF) {
			return nil // a closed day shorter than the plain one read: nothing new
		}
		return err
	}
	var out fact.Facts
	to, err := read(br, from, func(b []byte, off int64) {
		e, err := Parse(b)
		if err != nil {
			return
		}
		if ev, ok := eventFrom(e, off); ok {
			out.Events = append(out.Events, ev)
		} else if c, ok := forgeCallFrom(e, off); ok {
			out.ForgeCalls = append(out.ForgeCalls, c)
		}
	})
	if err != nil {
		return err
	}
	if closed {
		size = to
	}
	if to == from && !closed {
		return nil
	}
	state, err := json.Marshal(dayState{V: StateVersion, Closed: closed})
	if err != nil {
		return err
	}
	id.Size = size
	store.Note(id, path, from, to, state, out)
	return nil
}

// eventFrom is the hook event a parsed line at off says, and false for a
// line of a later schema, not the hooks' own, or of no session.
func eventFrom(e Event, off int64) (fact.Event, bool) {
	if e.Src != "hook" || e.Session == "" {
		return fact.Event{}, false
	}
	ev := fact.Event{Session: e.Session, Project: e.Project, Agent: e.Agent, Kind: e.Kind, At: e.TS, Offset: off}
	if e.Kind == Attention {
		ev.Detail = e.Str("why")
	}
	return ev, true
}

// forgeCallFrom is the forge call a parsed line at off says, and false for
// any other line, one with no agent, or one naming an API skein does not
// meter, which the index's table would refuse (#3586).
func forgeCallFrom(e Event, off int64) (fact.ForgeCall, bool) {
	api := e.Str(KeyForgeAPI)
	if e.Src != SrcForge || e.Kind != ForgeCall || e.Agent == "" || (api != spec.ForgeREST && api != spec.ForgeGraphQL) {
		return fact.ForgeCall{}, false
	}
	w, ok := e.Data[KeyForgeWrite].(bool)
	return fact.ForgeCall{Project: e.Project, Agent: e.Agent, API: api, Write: ok && w, At: e.TS, Offset: off}, true
}

// read hands line each whole line of br, which starts at offset from,
// trimmed and with blank ones left out, and is the offset past the last
// one: lines.From's rule. br's buffer is 2*MaxLine+1, so From reads
// through it, and a line past it is passed over.
func read(br *bufio.Reader, from int64, line func([]byte, int64)) (int64, error) {
	next, _, err := lines.From(br, from, 2*MaxLine, func(b []byte, off int64) {
		if t := bytes.TrimSpace(b); len(t) > 0 {
			line(t, off)
		}
	})
	return next, err
}
