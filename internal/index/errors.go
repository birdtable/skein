package index

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// The index's errors, by what the caller does about each. Every
// one is counted in Health, and on any of them a reader reads raw.
var (
	// ErrLocked: another process is writing. Nothing was written; read on.
	ErrLocked = errors.New("another skein holds the index's lock")
	// ErrRaced: a source's offset moved since it was resumed. That source
	// rolled back alone; resume it next round.
	ErrRaced = errors.New("the source was advanced by another round since it was resumed")
	// ErrCorrupt: the file is damaged. It is moved aside and made again.
	ErrCorrupt = errors.New("the index's file is damaged")
	// ErrFull: the disk is full. Read on; nothing is rebuilt.
	ErrFull = errors.New("the disk under the index is full")
	// ErrIO: the file could not be read or written.
	ErrIO = errors.New("the index's file could not be read or written")
	// ErrSchema: the file is of another schema, or a newer one this skein
	// must not touch.
	ErrSchema = errors.New("the index is of another schema")
	// ErrState: a parser's state was over its cap; the source is parsed
	// again from its start next round.
	ErrState = fact.ErrState
	// ErrNotLocal: the state folder is not on a local file system (rule 15).
	ErrNotLocal = errors.New("the index's folder is not on a local file system")
)

// classify is err as one of the errors above, by SQLite's code, never its
// message. One it can't place is returned as it is.
func classify(err error) error {
	var se *sqlite.Error
	if err == nil || !errors.As(err, &se) {
		return err
	}
	var as error
	switch se.Code() & 0xff {
	case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
		as = ErrLocked
	case sqlite3.SQLITE_CORRUPT, sqlite3.SQLITE_NOTADB:
		as = ErrCorrupt
	case sqlite3.SQLITE_FULL:
		as = ErrFull
	case sqlite3.SQLITE_READONLY, sqlite3.SQLITE_IOERR, sqlite3.SQLITE_CANTOPEN:
		as = ErrIO
	case sqlite3.SQLITE_SCHEMA:
		as = ErrSchema
	default:
		return err
	}
	return fmt.Errorf("%w: %w", as, err)
}

// Health is what the index could not do since it was opened, by class, the
// last error, and how many rounds committed. doctor prints it.
type Health struct {
	Commits int
	// Locked is a round another process held the lock for; Busy one that
	// found the database itself busy, which means a writer not holding the
	// lock, and is also ErrLocked.
	Locked, Busy, Raced, Corrupt, Full, IO, Schema, State, Deadline, Failed int
	Last                                                                    error
	LastAt                                                                  time.Time
}

type health struct {
	mu sync.Mutex
	h  Health
}

// Health is what the index could not do since it was opened.
func (x *Index) Health() Health {
	x.health.mu.Lock()
	defer x.health.mu.Unlock()
	return x.health.h
}

// count classifies err, counts it, and returns it classified.
func (x *Index) count(err error) error {
	if err == nil {
		return nil
	}
	busy := false
	var se *sqlite.Error
	if errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_BUSY {
		busy = true
	}
	err = classify(err)
	x.health.mu.Lock()
	defer x.health.mu.Unlock()
	h := &x.health.h
	switch {
	case busy:
		h.Busy++
	case errors.Is(err, ErrLocked):
		h.Locked++
	case errors.Is(err, ErrRaced):
		h.Raced++
	case errors.Is(err, ErrCorrupt):
		h.Corrupt++
	case errors.Is(err, ErrFull):
		h.Full++
	case errors.Is(err, ErrIO):
		h.IO++
	case errors.Is(err, ErrSchema):
		h.Schema++
	case errors.Is(err, ErrState):
		h.State++
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		h.Deadline++
	default:
		h.Failed++
	}
	h.Last, h.LastAt = err, x.now()
	return err
}

func (x *Index) committed() {
	x.health.mu.Lock()
	x.health.h.Commits++
	x.health.mu.Unlock()
}
