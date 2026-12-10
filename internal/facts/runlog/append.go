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
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Entry is one line for a run log: the repo and its runs folder, the
// day's log in it, the line, and its commit's message.
type Entry struct {
	Repo, Runs, File, Text, Message string
	// Once is a kept line, met in passing: not tried again after a
	// failure that passes, which must not spend the new line's time, and
	// not written where its file already holds it, since the try that kept
	// it may have landed.
	Once bool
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
	switch {
	case strings.ContainsAny(l.Text, "\r\n"):
		return "", errors.New("a run-log line is one line: it holds a line break")
	case strings.TrimSpace(l.Text) == "":
		return "", errors.New("a run-log line says something: it is empty")
	}
	pauses := Pauses()
	if l.Once {
		pauses = nil
	}
	passed, sent := false, l.Once
	for moved, wait := 0, 0; ; {
		if err := ctx.Err(); err != nil {
			return "", ended(l, err, passed)
		}
		at, err := forge.RunLog(ctx, l.Repo, l.File, "")
		if err == nil && sent && hasLine(at.Text, l.Text) {
			return at.Commit, nil
		}
		var commit string
		if err == nil {
			sent = true
			commit, err = forge.PutRunLog(ctx, spec.RunLogPut{Repo: l.Repo, Runs: l.Runs, File: l.File,
				Text: withLine(at.Text, l.Text), Parent: at.Commit, Message: l.Message})
		}
		switch {
		case errors.Is(err, spec.ErrRunLogTransient) && wait < len(pauses):
			passed = true
			if perr := pause(ctx, l, pauses[wait]); perr != nil {
				return "", ended(l, perr, passed)
			}
			wait++
			continue
		case errors.Is(err, spec.ErrRunLogMoved) && moved < retries:
			moved++
			continue
		case errors.Is(err, spec.ErrRunLogMoved):
			return "", fmt.Errorf("%s in %s: %d tries, each met the file moved by another line first: %w", l.File, l.Repo, moved+1, err)
		case err != nil:
			return "", err
		}
		return commit, readBack(ctx, forge, l, commit)
	}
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

// withLine is text with line added as its last line.
func withLine(text, line string) string {
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text + line + "\n"
}

// readBack is nil where l's line is in its file at commit, the commit the
// write made: read there, never at the branch, which can be served old.
func readBack(ctx context.Context, forge spec.Forge, l Entry, commit string) error {
	back, err := forge.RunLog(ctx, l.Repo, l.File, commit)
	if err != nil {
		return fmt.Errorf("%s in %s was written at %s and could not be read back: %w", l.File, l.Repo, commit, err)
	}
	if hasLine(back.Text, l.Text) {
		return nil
	}
	return fmt.Errorf("%s in %s was written at %s, and the line is not in it as read back", l.File, l.Repo, commit)
}
