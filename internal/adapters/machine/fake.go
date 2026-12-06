package machine

// A Locker in memory, for the tests of what takes a lock (#1104): the same
// answers as Files, and no file.

import (
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// lockEvery is how often a Fake lock that waits tries again.
const lockEvery = 20 * time.Millisecond

// Fake is a Locker that holds its locks in memory: a path held answers
// spec.ErrBusy, or once its wait passes, as Files does. The zero Fake is
// ready.
type Fake struct {
	mu   sync.Mutex
	held map[string]bool
}

var _ spec.Locker = (*Fake)(nil)

// Lock takes path, waiting up to wait for its holder to let it go.
func (f *Fake) Lock(path string, wait time.Duration) (spec.Held, error) {
	end := time.Now().Add(wait)
	for {
		if f.take(path) {
			return &fakeHeld{f: f, path: path}, nil
		}
		if !time.Now().Before(end) {
			return nil, spec.ErrBusy
		}
		time.Sleep(min(lockEvery, time.Until(end)))
	}
}

// Held is whether path is held now.
func (f *Fake) Held(path string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.held[path]
}

func (f *Fake) take(path string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.held[path] {
		return false
	}
	if f.held == nil {
		f.held = map[string]bool{}
	}
	f.held[path] = true
	return true
}

// fakeHeld is a lock Fake gave.
type fakeHeld struct {
	f    *Fake
	path string
	done bool
}

// Release lets the lock go; a second does nothing.
func (h *fakeHeld) Release() error {
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	if !h.done {
		delete(h.f.held, h.path)
		h.done = true
	}
	return nil
}
