//go:build cgo

package store

// The file opened again after a swap closed it. Where that opening fails the
// database is not open, and a request for a connection tries again: the
// first at once, and the ones after a failed try no more than once a
// reopenPause, so a file that won't open is not opened in a loop.

import (
	"cmp"
	"database/sql/driver"
	"fmt"
	"os"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// reopenPause is how long after a failed try the next one waits.
const reopenPause = time.Second

// TellFile has tell told when the database's file is not open though the
// writer is, and when it is open again, nil: spec.ErrNotReopened where it
// did not open again, once for each new reason, and spec.ErrNotClosed where
// its close never returned, after which it is not opened in this process. It
// is told before the request that met it is answered, so it must not wait. A
// later TellFile replaces tell; nil stops it.
func (w *Writer) TellFile(tell func(err error)) {
	if tell == nil {
		w.s.hot.tell.Store(nil)
		return
	}
	w.s.hot.tell.Store(&tell)
}

// tellFile tells TellFile's func err.
func (c *preparing) tellFile(err error) {
	if tell := c.tell.Load(); tell != nil {
		(*tell)(err)
	}
}

// notOpen is why no connection is to be had and no try may start now, nil
// where one may. Its caller holds mu and found inner nil.
func (c *preparing) notOpen() error {
	switch {
	case c.shut:
		return ErrClosed
	case c.hung != nil:
		return fmt.Errorf("%w: %s", spec.ErrNotClosed, c.path)
	case time.Now().Before(c.again):
		return c.why
	}
	return nil
}

// reopening begins one try to open the file again, which every request waits
// for, and is closed as it ends. Its caller holds mu.
func (c *preparing) reopening() <-chan struct{} {
	done := make(chan struct{})
	c.swapping = done
	go func() {
		err := c.openAgain()
		c.mu.Lock()
		if err != nil {
			c.again = time.Now().Add(cmp.Or(c.reopenEvery, reopenPause))
		}
		c.swapping = nil
		c.mu.Unlock()
		close(done)
	}()
	return done
}

// openAgain opens the file at the path and puts it in place, or keeps why it
// did not. swapping is set by its caller, so one runs at a time.
func (c *preparing) openAgain() error {
	next, err := c.opened()
	if err != nil {
		next, err = nil, fmt.Errorf("%w: %w", spec.ErrNotReopened, err)
	}
	c.mu.Lock()
	was := c.why
	c.inner, c.why = next, err
	c.mu.Unlock()
	if (was == nil) != (err == nil) || (err != nil && was.Error() != err.Error()) {
		c.tellFile(err)
	}
	return err
}

// opened is a connector of the file at the path. One that is gone is not
// opened: DuckDB would make an empty database in its place.
func (c *preparing) opened() (driver.Connector, error) {
	if _, err := os.Stat(c.path); err != nil {
		return nil, err
	}
	return c.remake()
}
