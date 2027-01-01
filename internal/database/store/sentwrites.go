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

// sentAnswers adds the column of what a write answered with, to a table made
// without it too.
const sentAnswers = `ALTER TABLE sent_writes ADD COLUMN IF NOT EXISTS answer VARCHAR`

// A message is sent again only until it is confirmed, so a row is kept for
// sentKept and the old ones go at most once in sentPruned.
const (
	sentKept   = 24 * time.Hour
	sentPruned = time.Hour
)

// What each write a message asks for runs besides its own, hot (hot.go).
var (
	sentKeep   = hot(`INSERT INTO sent_writes (run, number, stored_at) VALUES (?, CAST(? AS BIGINT), ?)`) //nolint:gochecknoglobals // a statement's text, hot (hot.go)
	sentAgain  = hot(sentKeep + ` ON CONFLICT DO NOTHING`)                                                //nolint:gochecknoglobals // a statement's text, hot (hot.go)
	sentAnswer = hot(`UPDATE sent_writes SET answer = ? WHERE run = ? AND number = ?`)                    //nolint:gochecknoglobals // a statement's text, hot (hot.go)
)

// once is wr, made only where the message that asked for it has not had its
// write stored: the message's row goes in wr's own transaction, so both are
// there or neither is. A write no message asked for is wr itself, and so is
// one of a ctx given the zero SentWrite.
func (w *Writer) once(ctx context.Context, wr write) write { return w.answering(ctx, nil, wr) }

// answering is once for a write that leaves its answer in into, nil for one
// that answers nothing: the answer is kept in the message's row, and read
// back into into where the message's write was stored before.
func (w *Writer) answering(ctx context.Context, into any, wr write) write {
	sent, ok := spec.SentWriteOf(ctx)
	if !ok || sent == (spec.SentWrite{}) {
		return wr
	}
	return func(ctx context.Context, tx *sql.Tx) error {
		now := time.Now().UTC()
		res, err := putNew(ctx, tx, sentKeep, sentAgain, sent.Run, sent.Number, now)
		if err != nil {
			return fmt.Errorf("keep message %d of run %s: %w", sent.Number, sent.Run, err)
		}
		added, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("keep message %d of run %s: %w", sent.Number, sent.Run, err)
		}
		if added == 0 {
			return firstAnswer(ctx, tx, sent, into) // stored when it was first sent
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
		if err := wr(ctx, tx); err != nil || into == nil {
			return err
		}
		return keepAnswer(ctx, tx, sent, into)
	}
}

func keepAnswer(ctx context.Context, tx *sql.Tx, sent spec.SentWrite, answer any) error {
	raw, err := spec.WriteDatabaseValue(answer)
	if err == nil {
		_, err = tx.ExecContext(ctx, sentAnswer, string(raw), sent.Run, sent.Number)
	}
	if err != nil {
		return fmt.Errorf("keep the answer to message %d of run %s: %w", sent.Number, sent.Run, err)
	}
	return nil
}

func firstAnswer(ctx context.Context, tx *sql.Tx, sent spec.SentWrite, into any) error {
	if into == nil {
		return nil
	}
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT answer FROM sent_writes WHERE run = ? AND number = ?`,
		sent.Run, sent.Number).Scan(&raw)
	if err == nil {
		err = spec.ReadDatabaseValue([]byte(raw), into)
	}
	if err != nil {
		return fmt.Errorf("read the answer to message %d of run %s: %w", sent.Number, sent.Run, err)
	}
	return nil
}

// queueAnswered is queueTo for a write that leaves its answer in into.
func (w *Writer) queueAnswered(ctx context.Context, table string, into any, wr write) error {
	return w.send(ctx, w.in, w.requests, job{w: w.answering(ctx, into, wr), table: table, what: caller(), err: make(chan error, 1)})
}
