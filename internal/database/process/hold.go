package process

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

// ErrRunning is a start refused because another skein-database of this user
// holds the lock.
var ErrRunning = errors.New("another skein-database runs for this user")

// lockWait outlasts the instant a probe of the lock shares it, which
// declines a taker, and no more: a start beside a running one ends at once.
const lockWait = time.Second

// A held is the user's one lock, whose note says what its holder is at.
type held struct {
	l     *lock.Lock
	start string
}

// hold takes the lock in the state folder, made private where it is missing.
func hold(ctx context.Context, state, start string) (*held, error) {
	if err := os.MkdirAll(state, 0o700); err != nil {
		return nil, fmt.Errorf("skein's state folder: %w", err)
	}
	path := filepath.Join(state, spec.DatabaseLockName)
	wait, cancel := context.WithTimeout(ctx, lockWait)
	defer cancel()
	l, err := lock.Wait(wait, path, path+".note")
	if h := (lock.Held{}); errors.As(err, &h) {
		if h.By == 0 {
			return nil, fmt.Errorf("%w: another process holds %s", ErrRunning, path)
		}
		return nil, fmt.Errorf("%w: process %d has held %s since %s", ErrRunning, h.By, path, h.Since.UTC().Format(time.RFC3339))
	}
	if err != nil {
		return nil, fmt.Errorf("skein-database's lock %s can't be taken: %w", path, err)
	}
	return &held{l: l, start: start}, nil
}

// at notes the step its holder is at, which is progress to whoever waits.
func (h *held) at(step string) error {
	if err := h.l.Note(spec.DatabaseHold{Start: h.start, Step: step}); err != nil {
		return fmt.Errorf("skein-database's lock: its note can't be written: %w", err)
	}
	return nil
}
