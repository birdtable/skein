package read

// The config homes are found again while the view runs: a home
// made after skein view started, a new run profile of the account switcher
// above all, is read in the next answer past the cache window, not at the
// next restart. Within the window every request shares one finding, so a
// machine that has not changed is not walked again on every poll.

import (
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// HomesTTL is how long one finding of the homes answers for: the session
// list's window, so a home and its sessions appear in the same answer.
const HomesTTL = 2 * time.Second

// A HomeFinder finds the machine's config homes and keeps the finding for
// TTL. It is safe to use from many requests at once.
type HomeFinder struct {
	// Find walks the machine for its homes (spec.ViewAccounts' Homes).
	Find func() []spec.ConfigHome
	TTL  time.Duration
	Now  func() time.Time

	mu    sync.Mutex
	at    time.Time
	homes []spec.ConfigHome
	found bool
}

// Homes is the last finding, or a fresh one where it is older than TTL.
func (f *HomeFinder) Homes() []spec.ConfigHome {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.Now()
	if !f.found || now.Sub(f.at) >= f.TTL || now.Before(f.at) {
		f.homes, f.at, f.found = f.Find(), now, true
	}
	return f.homes
}

// homes are the config homes now: FindHomes's where it is set, Homes
// otherwise.
func (c Config) homes() []spec.ConfigHome {
	if c.FindHomes != nil {
		return c.FindHomes()
	}
	return c.Homes
}
