package machine

// The machine's one file-lock primitive (resolution c014, #1104): go-files'
// lock (#3451), the kernel's lock on an opened file (flock(2) on Unix,
// LockFileEx on Windows), held for its holder's life. internal/jobs and the
// watch take theirs this way today, each with its own calls; they move to
// this in their own tickets.

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Files is the machine's Locker: an exclusive lock on the file at the path,
// made with its folder where it is missing. The kernel lets the lock go
// when its holder exits, even by kill -9, so a holder that dies frees it.
type Files struct{}

var _ spec.Locker = Files{}

// Lock takes the lock at path, waiting up to wait for another holder to let
// it go: spec.ErrBusy when it does not.
func (Files) Lock(path string, wait time.Duration) (spec.Held, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	var (
		l   *lock.Lock
		err error
	)
	if wait <= 0 {
		l, err = lock.Take(path, "")
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		l, err = lock.Wait(ctx, path, "")
		cancel()
	}
	if lock.IsHeld(err) {
		return nil, spec.ErrBusy
	}
	if err != nil {
		return nil, err
	}
	return &fileHeld{l: l}, nil
}

// fileHeld is a lock Files gave.
type fileHeld struct{ l *lock.Lock }

// Release lets the lock go; a second does nothing.
func (h *fileHeld) Release() error {
	if h.l == nil {
		return nil
	}
	err := h.l.Release()
	h.l = nil
	return err
}
