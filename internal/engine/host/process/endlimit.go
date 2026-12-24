package process

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// closeLimit is how long an ending Engine gives all its databases' closes
// together, after the loops have ended or been left behind. The whole end
// has a limit of its own over it (endwhole.go).
const closeLimit = 4 * time.Second

// closings are the databases whose close is running now, and since when,
// under a lock of its own: the closes hold the fleets' locks.
type closings struct {
	mu    sync.Mutex
	names map[string]time.Time
}

// close closes db, named name among the closes running meanwhile.
func (c *closings) close(name string, db io.Closer) error {
	c.mu.Lock()
	if c.names == nil {
		c.names = map[string]time.Time{}
	}
	c.names[name] = time.Now()
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.names, name)
	}()
	return db.Close()
}

// held is whether a close has been running for limit.
func (c *closings) held(limit time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, since := range c.names {
		if time.Since(since) >= limit {
			return true
		}
	}
	return false
}

// running names the databases being closed, or says what else holds a
// stop: a backup, export or restore.
func (c *closings) running() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, n := range slices.Sorted(maps.Keys(c.names)) {
		if n == "" {
			out = append(out, "the machine's database")
		} else {
			out = append(out, n+"'s database")
		}
	}
	return cmp.Or(strings.Join(out, " and "), "a database held by a backup, export or restore")
}

// endCloses runs closes, the ending Engine's, and is what they said. Where
// they have not returned within c.CloseLimit (closeLimit where zero), it
// says which database, and calls c.Abandon, which ends the process with the
// database open and the lock held until the process is gone. What was
// committed is in the database's log, which the next open reads.
func endCloses(c Config, fl *Fleets, closes func() error, cuts func(what string) (asked bool)) error {
	done := make(chan error, 1)
	go func() { done <- closes() }()
	limit := cmp.Or(c.CloseLimit, closeLimit)
	t := time.NewTimer(limit)
	defer t.Stop()
	select {
	case err := <-done:
		return err
	case <-t.C:
	}
	return abandon(c, fl, limit, cuts)
}

// abandon says which database did not close, keeps by cuts that the end is
// cut for it, and calls c.Abandon.
func abandon(c Config, fl *Fleets, limit time.Duration, cuts func(what string) (asked bool)) error {
	open := fl.ends.running()
	err := fmt.Errorf("%w within %s: %s; the engine ends without it, and what was committed is read at its next open",
		spec.ErrNotClosed, limit, open)
	if c.Say != nil {
		c.Say("%v", err)
	}
	if asked := cuts("the close of " + open); c.Abandon != nil {
		c.Abandon(asked)
	}
	return err
}

// leaveHeld abandons an ending Engine whose stop waits behind a close: one
// holding a fleets' lock, or one a loop is waiting out, keeps Run from ever
// reaching endCloses. From ctx's end until reached is closed, a close that
// has run for the limit is given up on, once closes has had half the limit
// more to close what still can be.
func leaveHeld(ctx context.Context, c Config, fl *Fleets, closes func() error, cuts func(what string) (asked bool), reached <-chan struct{}) {
	select {
	case <-ctx.Done():
	case <-reached:
		return
	}
	limit := cmp.Or(c.CloseLimit, closeLimit)
	t := time.NewTicker(max(limit/10, time.Millisecond))
	defer t.Stop()
	for {
		select {
		case <-reached:
			return
		case <-t.C:
		}
		if fl.ends.held(limit) {
			done := make(chan struct{})
			go func() {
				defer close(done)
				if err := closes(); err != nil && c.Say != nil {
					c.Say("%v", err)
				}
			}()
			select {
			case <-done:
			case <-time.After(limit / 2):
			}
			_ = abandon(c, fl, limit, cuts) //nolint:errcheck // said, and the process ends
			return
		}
	}
}
