//go:build cgo

package store

// The swap: a compaction's copy put in the database file's place under the
// same *sql.DB, so nothing that holds the database is handed another, or the
// same file closed and opened again (letGo, which puts nothing). The
// connector stops handing out connections, waits a bounded time for the
// ones in use to close, closes the file, puts the copy in its place and
// opens the file again; a connection of the file put away is never handed
// out again (hotConn's ResetSession and IsValid).

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// errReopen is a connection asked for after a swap that could not open the
// file again.
var errReopen = errors.New("the database did not open again after its file was closed")

// idleConns is database/sql's own number of idle connections a pool keeps,
// which a swap sets again after it closes them.
const idleConns = 2

// swapPoll is how often a swap looks whether the reads in flight have ended.
const swapPoll = time.Millisecond

// swap puts the file in place again: no connection is handed out while it
// runs, every one of the file in place is waited for until by, its
// connector is closed, put puts the new file at the path, and the path is
// opened again. db is the database the connections are pooled by, whose
// idle ones it closes.
//
// A read still running at by ends the swap with nothing closed and nothing
// put: swapped is false and the file is as it was. Once the connector is
// closed, put's error is the swap's, the file at the path opened again
// either way; an open that fails leaves every connection asked for after it
// failing with errReopen, said. A close that has not returned (ErrNotClosed)
// puts nothing and opens nothing: the file may still be held, so every
// connection asked for after it fails too.
func (c *preparing) swap(db *sql.DB, by time.Time, put func() error) (swapped bool, err error) {
	if c.path == "" {
		return false, errors.New("a database in memory is not swapped: closing it loses it")
	}
	c.mu.Lock()
	if c.swapping != nil {
		c.mu.Unlock()
		return false, errors.New("a swap of this database is already running")
	}
	done := make(chan struct{})
	c.swapping = done
	inner := c.inner
	c.gen++
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.swapping = nil
		c.mu.Unlock()
		close(done)
	}()
	db.SetMaxIdleConns(0) // the idle ones close now
	db.SetMaxIdleConns(idleConns)
	for {
		c.mu.Lock()
		// of every generation: a swap that gave up raised it with the file
		// still open, and a read from before that try may run yet
		n := 0
		for _, open := range c.open {
			n += open
		}
		c.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(by) {
			return false, fmt.Errorf("%d reads of the database still ran when the hold ended", n)
		}
		time.Sleep(swapPoll)
	}
	var closeErr error
	returned := make(chan struct{})
	if cl, ok := inner.(io.Closer); ok {
		closeErr = closeAt(c.path, c.within(), func() error {
			defer close(returned)
			return cl.Close()
		})
	}
	if errors.Is(closeErr, spec.ErrNotClosed) {
		c.mu.Lock()
		c.inner, c.hung = nil, returned
		c.mu.Unlock()
		return false, fmt.Errorf("close the database for its swap: %w", closeErr)
	}
	var putErr error
	if closeErr == nil {
		putErr = put()
	}
	next, openErr := c.remake()
	c.mu.Lock()
	c.inner = next
	c.mu.Unlock()
	if openErr != nil {
		openErr = fmt.Errorf("%w: %w", errReopen, openErr)
	}
	if closeErr != nil {
		return false, errors.Join(fmt.Errorf("close the database for its swap: %w", closeErr), openErr)
	}
	if putErr != nil {
		return false, errors.Join(putErr, openErr)
	}
	return true, openErr
}
