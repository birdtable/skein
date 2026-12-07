package plan

// A project's round lock, on go-files' lock: flock(2) on the lock file,
// and the holder's note in a file beside it, written by a temp file and a
// rename, so a reader never reads half of one.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/go-files/lock"
)

// A WatchLock is a project's round lock, one round of its plan and apply
// at a time: its file held with flock(2) for as long as the holder keeps
// it, so a holder that dies, however it dies, lets it go, as a job's slot
// does (internal/jobs).
type WatchLock struct{ l *lock.Lock }

// NotePath is where the holder of the lock at path writes its note: beside
// it, never in it, so the note is replaced whole.
func NotePath(path string) string { return path + ".note" }

// Release lets the lock go, and its note with it.
func (l *WatchLock) Release() error {
	if l == nil || l.l == nil {
		return nil
	}
	err := l.l.Release()
	l.l = nil
	return err
}

// A Rounding is who holds a project's round lock, as its note says: the
// process, since when, and the command it runs.
type Rounding struct {
	PID     int       `json:"pid"`
	Since   time.Time `json:"since"`
	Command string    `json:"command,omitempty"`
}

// LockRoundWithin is LockRound waiting at most d, or until ctx ends: false,
// with the holder as its note says, where another holds the lock that long.
func LockRoundWithin(ctx context.Context, path string, d time.Duration) (*WatchLock, Rounding, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, max(d, 0))
	defer cancel()
	return lockRound(ctx, path)
}

// LockRound takes a project's round lock at path, waiting for it: one plan
// and its apply at a time per project, so a person's up --apply or start
// --apply and a worker's round never plan the same start from one
// world and both run it. The holder lets it go when its apply ends.
func LockRound(ctx context.Context, path string) (*WatchLock, error) {
	l, _, _, err := lockRound(ctx, path)
	return l, err
}

// LockRoundSaying is LockRound, saying at once, through say, who holds the
// lock when it must wait for it: a park or a start that waits never looks
// like one that did nothing.
func LockRoundSaying(ctx context.Context, path, project string, say func(string, ...any)) (*WatchLock, error) {
	l, by, ok, err := TryRound(ctx, path)
	if err != nil || ok {
		return l, err
	}
	say("waiting for %s's round lock: %s holds it", project, by.Words(time.Now()))
	return LockRound(ctx, path)
}

// TryRound takes the round lock at path if it is free, and is otherwise
// false at once, with the holder as its note says.
func TryRound(ctx context.Context, path string) (*WatchLock, Rounding, bool, error) {
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	return lockRound(ctx, path)
}

// lockRound takes the round lock at path until ctx ends, and notes who
// holds it.
func lockRound(ctx context.Context, path string) (*WatchLock, Rounding, bool, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, Rounding{}, false, err
	}
	l, err := lock.Wait(ctx, path, NotePath(path))
	if lock.IsHeld(err) {
		return nil, roundNote(path), false, nil
	}
	if err != nil {
		return nil, Rounding{}, false, err
	}
	me := Rounding{PID: os.Getpid(), Since: time.Now().UTC(), Command: thisCommand()}
	_ = l.Note(me) //nolint:errcheck // the note names the holder for a message only; the lock is held without it
	return &WatchLock{l: l}, me, true, nil
}

// roundNote is who the note beside path says holds the round lock: zero
// when it names nobody.
func roundNote(path string) Rounding {
	h, raw, err := lock.Holder(NotePath(path))
	if err != nil || h.By == 0 {
		return Rounding{}
	}
	r := Rounding{PID: h.By, Since: h.Since}
	if raw != nil {
		_ = json.Unmarshal(raw, &r) //nolint:errcheck // a torn command leaves the pid and the time
	}
	return r
}

// thisCommand is this process's command, what a waiter is told holds the
// round: its program by base name, its first two words (the command and
// the agent it names) and its flags without their values, never a note's
// text or a file's path.
func thisCommand() string {
	if len(os.Args) == 0 {
		return ""
	}
	return commandWords(os.Args)
}

// commandWords is thisCommand of args.
func commandWords(args []string) string {
	out, words := []string{filepath.Base(args[0])}, 0
	for _, a := range args[1:] {
		switch {
		case strings.HasPrefix(a, "-"):
			flag, _, _ := strings.Cut(a, "=")
			out = append(out, flag)
		case words < 2:
			out = append(out, a)
			words++
		}
	}
	return strings.Join(out, " ")
}

// Words are the holder as a person reads it: its command, pid and since
// when, or "another command" when its note names nobody.
func (r Rounding) Words(now time.Time) string {
	if r.PID <= 0 {
		return "another command"
	}
	what := "pid " + strconv.Itoa(r.PID)
	if r.Command != "" {
		what = r.Command + ", " + what
	}
	if held := now.Sub(r.Since).Round(time.Second); !r.Since.IsZero() && held > 0 {
		what += ", for " + held.String()
	}
	return what
}
