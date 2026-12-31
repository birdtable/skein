//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// lookedAt reads a fleet's last look.
const lookedAt = `SELECT looked_at FROM app_looks WHERE project = ?`

// PutAppLook is spec.AppLooks's, on app_looks: a look as late or later
// stands, and is no error.
func (w *Writer) PutAppLook(ctx context.Context, project string, at time.Time) error {
	err := w.MoveAppLook(ctx, spec.AppLookMove{Project: project, At: at})
	if way, _ := errors.AsType[*spec.AppLookInTheWay](err); way != nil {
		err = nil
	}
	return err
}

// MoveAppLook writes m on its condition, or is a *spec.AppLookInTheWay with
// the look that stands. The clock is read as it is written: a look that
// waited to be must not take one put meanwhile for one ahead of the clock.
func (w *Writer) MoveAppLook(ctx context.Context, m spec.AppLookMove) error {
	if err := spec.CheckAppLook(m.Project, m.At); err != nil {
		return err
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		held, err := appLooked(tx.QueryRowContext(ctx, lookedAt, m.Project))
		if err != nil {
			return err
		}
		next, moves := spec.NextAppLook(held, m.At, time.Now())
		if !moves {
			return &spec.AppLookInTheWay{Project: m.Project, Held: held}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO app_looks (project, looked_at) VALUES (?, ?)
			ON CONFLICT (project) DO UPDATE SET looked_at = excluded.looked_at`, m.Project, next.UTC()); err != nil {
			return fmt.Errorf("put the last look at %s: %w", m.Project, err)
		}
		return nil
	})
}

// AppLooked is spec.AppLooks's, read from the database directly: what has
// committed.
func (w *Writer) AppLooked(ctx context.Context, project string) (time.Time, error) {
	return appLooked(w.s.db.QueryRowContext(ctx, lookedAt, project))
}

// appLooked is the time row holds, zero where there is no row.
func appLooked(row *sql.Row) (time.Time, error) {
	var at time.Time
	switch err := row.Scan(&at); {
	case errors.Is(err, sql.ErrNoRows):
		return time.Time{}, nil
	case err != nil:
		return time.Time{}, fmt.Errorf("read the last look: %w", err)
	}
	return at.UTC(), nil
}
