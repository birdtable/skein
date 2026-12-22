//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A write is one write of the record, made inside the transaction commit
// hands it.
type write func(ctx context.Context, tx *sql.Tx) error

// putWrite is Put's write: facts and source's cursor. A fact with no entity
// or field refuses the whole write, and a fact already held by its natural
// key (entity, field, source, at) is skipped.
func putWrite(facts []spec.Fact, source, cursor string) write {
	return func(ctx context.Context, tx *sql.Tx) error {
		for i, f := range facts {
			if f.Entity == "" || f.Field == "" {
				return fmt.Errorf("fact %d of %d has no entity or no field: the round is refused", i+1, len(facts))
			}
		}
		for _, f := range facts {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO facts (entity, field, value, source, read_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
				f.Entity, f.Field, f.Value, f.Source, f.At.UTC()); err != nil {
				return fmt.Errorf("put a fact of %s: %w", f.Entity, err)
			}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO cursors (source, cursor) VALUES (?, ?) ON CONFLICT (source) DO UPDATE SET cursor = excluded.cursor`,
			source, cursor); err != nil {
			return fmt.Errorf("put the cursor of %s: %w", source, err)
		}
		return nil
	}
}

// claimWrite is Claim's write: one claim row, which never updates another.
func claimWrite(entity, field, value, source string, confidence spec.Confidence) write {
	return func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO claims (entity, field, value, source, confidence) VALUES (?, ?, ?, ?, ?)`,
			entity, field, value, source, int(confidence))
		return err
	}
}

// commit makes ws in one transaction, and its answer's i-th error is ws[i]'s:
// every one nil once the transaction commits. When a write fails, the
// transaction is rolled back and each write is made again in a transaction
// of its own, so a write that fails fails alone and leaves nothing behind,
// and the others land.
func (s *Store) commit(ctx context.Context, ws []write) []error {
	errs := make([]error, len(ws))
	err := s.inOne(ctx, ws)
	if err == nil {
		return errs
	}
	if len(ws) == 1 || ctx.Err() != nil {
		for i := range errs {
			errs[i] = err
		}
		return errs
	}
	for i, w := range ws {
		errs[i] = s.inOne(ctx, []write{w})
	}
	return errs
}

// undoKey is the context key a write finds its transaction's undos under.
type undoKey struct{}

// onRollback has undo called if the transaction ctx's write is made in does
// not commit: what the write changed in memory goes back with its rows, so
// the write made again finds the memory as it was. Undos are called the
// latest first.
func onRollback(ctx context.Context, undo func()) {
	if to, ok := ctx.Value(undoKey{}).(*[]func()); ok {
		*to = append(*to, undo)
	}
}

// inOne makes ws in one transaction: all of them, or none when one fails,
// and then what they changed in memory is undone (onRollback).
func (s *Store) inOne(ctx context.Context, ws []write) (err error) {
	var undos []func()
	defer func() {
		if err != nil {
			for _, undo := range slices.Backward(undos) {
				undo()
			}
		}
	}()
	ctx = context.WithValue(ctx, undoKey{}, &undos)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if rerr := tx.Rollback(); !errors.Is(rerr, sql.ErrTxDone) {
			err = errors.Join(err, rerr)
		}
	}()
	for _, w := range ws {
		if err := w(ctx, tx); err != nil {
			return err
		}
	}
	return tx.Commit()
}
