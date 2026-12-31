//go:build cgo

package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// sentWrites is the database's own table of the messages whose writes it has
// stored: no part of the record, so no step of its versions. Every writer
// makes it where it is missing as it starts.
const sentWrites = `CREATE TABLE IF NOT EXISTS sent_writes (
	run VARCHAR NOT NULL, number UBIGINT NOT NULL, stored_at TIMESTAMPTZ NOT NULL,
	PRIMARY KEY (run, number))`

// A message is sent again only until it is confirmed, so a row is kept for
// sentKept and the old ones go at most once in sentPruned.
const (
	sentKept   = 24 * time.Hour
	sentPruned = time.Hour
)

// once is wr, made only where the message that asked for it has not had its
// write stored: the message's row goes in wr's own transaction, so both are
// there or neither is. A write no message asked for is wr itself.
func (w *Writer) once(ctx context.Context, wr write) write {
	sent, ok := spec.SentWriteOf(ctx)
	if !ok {
		return wr
	}
	return func(ctx context.Context, tx *sql.Tx) error {
		now := time.Now().UTC()
		res, err := tx.ExecContext(ctx, `INSERT INTO sent_writes (run, number, stored_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
			sent.Run, sent.Number, now)
		if err != nil {
			return fmt.Errorf("keep message %d of run %s: %w", sent.Number, sent.Run, err)
		}
		added, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("keep message %d of run %s: %w", sent.Number, sent.Run, err)
		}
		if added == 0 {
			return nil // stored when it was first sent
		}
		// only the writer's goroutine reads and moves pruned. A transaction
		// that then fails leaves it moved, which puts the next prune off by
		// sentPruned at most.
		if now.Sub(w.pruned) >= sentPruned {
			if _, err := tx.ExecContext(ctx, `DELETE FROM sent_writes WHERE stored_at < ?`, now.Add(-sentKept)); err != nil {
				return fmt.Errorf("drop the old sent writes: %w", err)
			}
			w.pruned = now
		}
		return wr(ctx, tx)
	}
}
