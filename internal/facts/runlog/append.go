package runlog

// The run log's one writer: a line appended to a day's log on the
// run repo's default branch, through the forge, by the fleet's worker. Each
// try reads the file at the branch's head commit, adds the line to what it
// just read and sends the file whole over that version; a file that moved
// meanwhile is read again and tried again, within the roster's bound. The
// write is then read back at the commit it made.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Entry is one line for a run log: the repo and its runs folder, the
// day's log in it, the line, and its commit's message.
type Entry struct {
	Repo, Runs, File, Text, Message string
	// Team and Who are the team whose folder the line goes to where its
	// day's log is there, and the agent whose line it is: a held line's.
	Team, Who string
	// Why is what kept a held line from being written as it came, "" for one
	// held for its writer's next turn, and Held when it was kept.
	Why  string
	Held time.Time
	// Once is a kept line, met in passing: not tried again after a
	// failure that passes, which must not spend the new line's time, and
	// not written where its file already holds it, since the try that kept
	// it may have landed.
	Once bool
	// Read, where set, is File as the caller has just read it at the
	// branch's head: the first try writes over it and does not read again.
	Read *spec.RunLogFile
	// Wrote, where set, is told the file the lines went to: File, or a
	// further file of its day where File was full.
	Wrote func(file string)
	// Pause waits d or ends with ctx; nil is a timer. A test hands in a
	// pause that records.
	Pause func(ctx context.Context, d time.Duration) error
}

// Pauses are the waits before each new try of a read or a write that failed
// in a way that passes: three tries more, about seven seconds in all.
func Pauses() []time.Duration {
	return []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}
}

// Append writes l.Text as the last line of l.File through forge, and is
// the commit that holds it. A file that moved is tried again up to retries
// more times; past that, and on any other refusal, the error says so.
func Append(ctx context.Context, forge spec.Forge, l Entry, retries int) (string, error) {
	return AppendAll(ctx, forge, l, []string{l.Text}, retries)
}

// AppendAll is Append of each of texts, in order, as the last lines of
// l.File in one commit; where l is Once, a text the file holds already is
// not written again.
func AppendAll(ctx context.Context, forge spec.Forge, l Entry, texts []string, retries int) (string, error) {
	if err := oneLineEach(texts); err != nil {
		return "", err
	}
	pauses := Pauses()
	if l.Once {
		pauses = nil
	}
	try, sent := tries{pauses: pauses, retries: retries}, l.Once
	for {
		if err := ctx.Err(); err != nil {
			return "", ended(l, err, try.passed)
		}
		at, err := l.read(ctx, forge)
		l.Read = nil
		missing := unwritten(at.Text, texts, sent)
		if len(missing) == 0 {
			wrote(l)
			return at.Commit, nil
		}
		if full(at.Text, missing, err) {
			if l, err = onward(l); err != nil {
				return "", err
			}
			texts = missing // a line an earlier file holds is written
			continue
		}
		var commit string
		if err == nil {
			sent = true
			commit, err = forge.PutRunLog(ctx, spec.RunLogPut{Repo: l.Repo, Runs: l.Runs, File: l.File,
				Text: withLines(at.Text, missing), Parent: at.Commit, Message: l.Message})
		}
		if err != nil {
			if err = try.again(ctx, l, err); err != nil {
				return "", err
			}
			continue
		}
		wrote(l)
		return commit, readBack(ctx, forge, l, texts, commit)
	}
}

// read is l's file at the branch's head, as its caller read it or read now.
func (e Entry) read(ctx context.Context, forge spec.Forge) (spec.RunLogFile, error) {
	if e.Read != nil {
		return *e.Read, nil
	}
	return forge.RunLog(ctx, e.Repo, e.File, "")
}

// unwritten is which of texts are still to write over a file read as text:
// all of them before a write was sent, and after it those text does not
// hold. A full file's text comes with its refusal, so a write that landed
// before the file grew past what the forge writes is seen there.
func unwritten(text string, texts []string, sent bool) []string {
	if !sent {
		return texts
	}
	return notIn(text, texts)
}

// full is whether a file read as text, or refused with err, takes no
// missing lines more.
func full(text string, missing []string, err error) bool {
	if err != nil {
		return errors.Is(err, spec.ErrRunLogFull)
	}
	return len(withLines(text, missing)) > spec.RunLogMost
}

// onward is l in the further file of its day, for a full one.
func onward(l Entry) (Entry, error) {
	next, ok := further(l.File)
	if !ok {
		return l, fmt.Errorf("%s in %s: it and every further file of its day is full: %w", l.File, l.Repo, spec.ErrRunLogFull)
	}
	l.File = next
	return l, nil
}

// tries are the new tries of one write: a wait after each failure that
// passes, and another turn after each time the file had moved.
type tries struct {
	pauses       []time.Duration
	retries      int
	waits, moved int
	passed       bool // a failure that passes was met
}

// again is nil where l's write is tried again after err, its pause made,
// and else the error the write ends on.
func (t *tries) again(ctx context.Context, l Entry, err error) error {
	switch {
	case errors.Is(err, spec.ErrRunLogTransient) && t.waits < len(t.pauses):
		t.passed = true
		if perr := pause(ctx, l, t.pauses[t.waits]); perr != nil {
			return ended(l, perr, t.passed)
		}
		t.waits++
		return nil
	case errors.Is(err, spec.ErrRunLogMoved) && t.moved < t.retries:
		t.moved++
		return nil
	case errors.Is(err, spec.ErrRunLogMoved):
		return fmt.Errorf("%s in %s: %d tries, each met the file moved by another line first: %w", l.File, l.Repo, t.moved+1, err)
	}
	return err
}

func wrote(l Entry) {
	if l.Wrote != nil {
		l.Wrote(l.File)
	}
}

// furtherName is a day's log's name without its .md, and which further
// file of the day it is.
var furtherName = regexp.MustCompile(`^(.*/[0-9]{4}-[0-9]{2}-[0-9]{2})(?:_([0-9]{2}))?\.md$`)

// further is the file of the same day after file: _02, _03 and on, which
// sort after the day's own by name, so the newest line is still read first.
// False past _99, or for a name that is no day's log.
func further(file string) (string, bool) {
	m := furtherName.FindStringSubmatch(file)
	if m == nil {
		return "", false
	}
	n := 1
	if m[2] != "" {
		n, _ = strconv.Atoi(m[2]) //nolint:errcheck // two digits, by the pattern
	}
	if n >= 99 {
		return "", false
	}
	return fmt.Sprintf("%s_%02d.md", m[1], n+1), true
}

// oneLineEach is why one of texts can't be a run log's line, nil where
// each can.
func oneLineEach(texts []string) error {
	for _, text := range texts {
		switch {
		case strings.ContainsAny(text, "\r\n"):
			return errors.New("a run-log line is one line: it holds a line break")
		case strings.TrimSpace(text) == "":
			return errors.New("a run-log line says something: it is empty")
		}
	}
	return nil
}

// pause waits d, or less where ctx ends first.
func pause(ctx context.Context, l Entry, d time.Duration) error {
	if l.Pause != nil {
		return l.Pause(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// ended is the error of a write whose time ran out: one that was meeting
// failures that pass says so, which is what a caller keeps a line on.
func ended(l Entry, err error, passed bool) error {
	if passed {
		return fmt.Errorf("%s in %s: the forge kept failing in a way that passes, and the time ran out: %w", l.File, l.Repo, errors.Join(spec.ErrRunLogTransient, err))
	}
	return fmt.Errorf("%s: %w", l.File, err)
}

// hasLine is whether text holds line as one of its lines.
func hasLine(text, line string) bool {
	for got := range strings.SplitSeq(text, "\n") {
		if got == line {
			return true
		}
	}
	return false
}

// notIn is each of texts that text does not hold as a line, in order.
func notIn(text string, texts []string) []string {
	var out []string
	for _, t := range texts {
		if !hasLine(text, t) {
			out = append(out, t)
		}
	}
	return out
}

// withLine is text with line added as its last line.
func withLine(text, line string) string {
	return withLines(text, []string{line})
}

// withLines is text with lines added as its last lines, in order.
func withLines(text string, lines []string) string {
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text + strings.Join(lines, "\n") + "\n"
}

// readBack is nil where each of texts is in l's file at commit, the commit
// the write made: read there, never at the branch, which can be served old.
func readBack(ctx context.Context, forge spec.Forge, l Entry, texts []string, commit string) error {
	back, err := forge.RunLog(ctx, l.Repo, l.File, commit)
	if err != nil {
		return fmt.Errorf("%s in %s was written at %s and could not be read back: %w", l.File, l.Repo, commit, err)
	}
	if missing := notIn(back.Text, texts); len(missing) > 0 {
		return fmt.Errorf("%s in %s was written at %s, and %d of its %d lines are not in it as read back", l.File, l.Repo, commit, len(missing), len(texts))
	}
	return nil
}
