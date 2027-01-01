//go:build cgo

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A whole read is one that goes over most of the database's file: the
// ledger from its start, a backup, a compaction's copy, a sweep. DuckDB
// keeps every block it reads until it needs the room, and a file's bound is
// twice its size, so it never does: the first round's read of a 640 MB file
// left 348 MB of blocks in memory, and the busy fleet then read 1 MB of the
// file in five minutes.
//
// DuckDB has no statement that gives blocks back. Lowering its memory_limit
// for a moment does, and must not be used: a statement that runs in that
// moment is refused, and a rollback refused its memory makes DuckDB end the
// whole database. So the file is closed and opened again where a
// compaction's copy is put in place (swap), which no statement runs beside.

// blocksKept is the memory, in bytes, of blocks that are left alone: under
// it, opening the file again gives back too little to do it.
const blocksKept = 32 << 20

// whole counts a whole read begun, and answers what counts it ended.
func (c *preparing) whole() (end func()) {
	if c == nil {
		return func() {}
	}
	c.wholes.Add(1)
	return func() {
		c.filled.Store(true)
		c.wholes.Add(-1)
	}
}

// letGo gives back the blocks a whole read left in memory, where no whole
// read runs, no compaction records the writer's statements and no
// connection is in use. It is a try and never a wait for a read: a
// statement asked for meanwhile would wait behind that read too. A database
// in memory is never closed, since that loses it. Where
// something runs the blocks stay, and the next call tries again: a round's
// read of the ledger is one. Its error is a database that did not open again.
func (w *Writer) letGo(ctx context.Context) error {
	c := w.s.hot
	due := func() bool {
		return c != nil && c.path != "" && c.filled.Load() && c.wholes.Load() == 0 && c.rec.Load() == nil
	}
	if !due() {
		return nil
	}
	err := w.alone(ctx, "give a whole read's memory back", func(ctx context.Context) error {
		if !due() {
			return nil
		}
		var held int64
		if err := w.s.db.QueryRowContext(ctx, `SELECT memory_usage_bytes FROM duckdb_memory() WHERE tag = 'BASE_TABLE'`).Scan(&held); err != nil {
			return fmt.Errorf("read the memory of the database's blocks: %w", err)
		}
		if held <= blocksKept {
			c.filled.Store(false)
			return nil
		}
		if w.s.db.Stats().InUse > 0 {
			return nil
		}
		swapped, err := c.swap(w.s.db, time.Now(), func() error { return nil })
		if swapped {
			c.filled.Store(false)
			c.letGone.Add(1)
		}
		return err
	})
	if errors.Is(err, spec.ErrNotReopened) || errors.Is(err, spec.ErrNotClosed) {
		return err
	}
	return nil // what the read left stays, which costs memory and no read
}
