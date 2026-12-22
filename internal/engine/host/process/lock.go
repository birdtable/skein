package process

// One engine per user: go-files' lock, flock(2) on a file in skein's state
// folder, which the kernel lets go when its holder ends, however it ends,
// and a note beside it naming the process that holds it.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// LockName is the engine's lock in skein's state folder.
const LockName = spec.EngineLockName

// ErrRunning is a start refused because another skein-engine of this user
// holds the engine's lock.
var ErrRunning = errors.New("another skein-engine runs for this user")

// lockWait is how long a start waits for an engine that is stopping to let
// its lock go, and lockPoll how often it looks.
const (
	lockWait = 20 * time.Second
	lockPoll = 100 * time.Millisecond
)

// holdOnceFree is hold, waiting up to lockWait for a holder that answers no
// call: it is stopping, and the command that starts this engine found it
// down. One that answers, or a nil answers, is ErrRunning at once.
func holdOnceFree(ctx context.Context, path string, answers func(ctx context.Context) bool) (*lock.Lock, error) {
	by := time.Now().Add(lockWait)
	for {
		l, err := hold(path)
		if !errors.Is(err, ErrRunning) || answers == nil || !time.Now().Before(by) || answers(ctx) {
			return l, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(lockPoll):
		}
	}
}

// hold takes the lock at path, its folder made private if it is missing,
// with the note beside it naming this process. One another process holds
// is ErrRunning, naming that process and since when, as its note says.
func hold(path string) (*lock.Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("the engine's lock %s: %w", path, err)
	}
	l, err := lock.Take(path, path+".note")
	if h := (lock.Held{}); errors.As(err, &h) {
		if h.By == 0 {
			return nil, fmt.Errorf("%w: another process holds %s", ErrRunning, path)
		}
		return nil, fmt.Errorf("%w: process %d has held %s since %s", ErrRunning, h.By, path, h.Since.UTC().Format(time.RFC3339))
	}
	if err != nil {
		return nil, fmt.Errorf("the engine's lock %s can't be taken: %w", path, err)
	}
	if err := l.Note(nil); err != nil {
		return nil, errors.Join(fmt.Errorf("the engine's lock %s: its note can't be written: %w", path, err), l.Release())
	}
	return l, nil
}
