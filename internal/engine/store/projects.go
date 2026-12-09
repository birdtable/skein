//go:build cgo

package store

// projects, the machine's registry of projects, written by the machine
// database's one writer.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.ProjectRows = (*Writer)(nil)

// Projects is spec.ProjectRows's, read from the database directly: what has
// committed, by name.
func (w *Writer) Projects(ctx context.Context) (out []spec.ProjectEntry, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT name, roster, registered_at FROM projects ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("read the registry of projects: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var e spec.ProjectEntry
		if err := rows.Scan(&e.Name, &e.File, &e.Registered); err != nil {
			return nil, fmt.Errorf("read the registry of projects: %w", err)
		}
		e.Registered = e.Registered.UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}

// PutProject is spec.ProjectRows's: e written over the row of its name. A
// roster that is no absolute path is refused.
func (w *Writer) PutProject(ctx context.Context, e spec.ProjectEntry) error {
	if e.Name == "" || (!strings.HasPrefix(e.File, "/") && (len(e.File) < 2 || e.File[1] != ':')) {
		return fmt.Errorf("%w: a project names itself and its roster by a full path: %+v", spec.ErrRefusedRow, e)
	}
	if e.Registered.IsZero() {
		e.Registered = time.Now()
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO projects (name, roster, registered_at) VALUES (?, ?, ?)
			ON CONFLICT (name) DO UPDATE SET roster = excluded.roster, registered_at = excluded.registered_at`,
			e.Name, e.File, e.Registered.UTC())
		if err != nil {
			return fmt.Errorf("register the project %s: %w", e.Name, refusedRow(err))
		}
		return nil
	})
}

// ForgetProject is spec.ProjectRows's: the row of name dropped, and whether
// it was there.
func (w *Writer) ForgetProject(ctx context.Context, name string) (bool, error) {
	var gone bool
	err := w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM projects WHERE name = ?`, name)
		if err != nil {
			return fmt.Errorf("forget the project %s: %w", name, err)
		}
		n, err := res.RowsAffected()
		gone = n > 0
		return err
	})
	return gone, err
}
