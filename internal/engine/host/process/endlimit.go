package process

import (
	"cmp"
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
// together: with the 5 s the door gives open calls, it stays under the 10 s
// skein engine stop waits.
const closeLimit = 4 * time.Second

// closings are the databases whose close is running now, under a lock of its
// own: the closes hold the fleets' locks.
type closings struct {
	mu    sync.Mutex
	names map[string]bool
}

// close closes db, named name among the closes running meanwhile.
func (c *closings) close(name string, db io.Closer) error {
	c.mu.Lock()
	if c.names == nil {
		c.names = map[string]bool{}
	}
	c.names[name] = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.names, name)
	}()
	return db.Close()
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
func endCloses(c Config, fl *Fleets, closes func() error) error {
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
	err := fmt.Errorf("%w within %s: %s; the engine ends without it, and what was committed is read at its next open",
		spec.ErrNotClosed, limit, fl.ends.running())
	if c.Say != nil {
		c.Say("%v", err)
	}
	if c.Abandon != nil {
		c.Abandon()
	}
	return err
}
