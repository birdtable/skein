//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
)

// A whole read is one that goes over most of the database's file: the
// ledger from its start, an export, a sweep. DuckDB keeps every block it
// reads until it needs the room, and a file's bound is twice its size, so it
// never does: the first round's read of a 640 MB file left 348 MB of blocks
// in memory, and the busy fleet then read 1 MB of the file in five minutes.
// DuckDB has no statement that gives blocks back. Lowering its memory_limit
// does, and the limit goes up again in the same call.

// afterWhole is the memory, in bytes, a database is brought down to as its
// last whole read ends: the least a busy fleet of 44 agents ran on with no
// statement refused.
const afterWhole = 128 << 20

// wholeReads counts the whole reads of one database under way.
type wholeReads struct {
	mu sync.Mutex
	n  int
}

// whole counts a whole read of db begun, and answers what ends it. The last
// one to end gives back the blocks they read; while another runs nothing is
// given back, since the limit is low for that moment and a whole read may
// need more.
func (c *preparing) whole(db *sql.DB) (end func(context.Context) error) {
	if c == nil {
		return func(context.Context) error { return nil }
	}
	c.wholes.mu.Lock()
	defer c.wholes.mu.Unlock()
	c.wholes.n++
	return func(ctx context.Context) error {
		c.wholes.mu.Lock()
		defer c.wholes.mu.Unlock()
		if c.wholes.n--; c.wholes.n > 0 || c.bound <= c.least {
			return nil
		}
		return c.giveBack(context.WithoutCancel(ctx), db)
	}
}

// giveBack lowers db's memory_limit to c.least and raises it to its bound
// again. Where what can't be put away is more than c.least, DuckDB gives
// back what it can, refuses the lower limit and keeps the one it had, which
// is no failure. Its error is a limit that did not go up again.
func (c *preparing) giveBack(ctx context.Context, db *sql.DB) error {
	up := setMemory(c.bound)
	_, err := db.ExecContext(ctx, setMemory(c.least)+"; "+up)
	if err == nil {
		return nil
	}
	if _, uerr := db.ExecContext(ctx, up); uerr != nil {
		return fmt.Errorf("put the database's memory limit back: %w", errors.Join(err, uerr))
	}
	return nil
}
