//go:build cgo

package store

// projects, the machine's registry of projects, written by the machine
// database's one writer.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.ProjectRows = (*Writer)(nil)

// keptProjects is the registry of projects as its writer last read it,
// kept until one of the writer's writes moves it. The writer is the
// registry's one writer, so a read between two writes would read the
// database for what it already holds: the Engine answers every hook call
// with a lookup in it.
type keptProjects struct {
	mu sync.Mutex
	// moved counts the writes that dropped what was kept, so a read that
	// began before one keeps nothing.
	moved uint64
	rows  []spec.ProjectEntry
	held  bool
}

// get is what is kept and whether anything is, and the writes counted so
// far, for keep.
func (k *keptProjects) get() ([]spec.ProjectEntry, bool, uint64) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.rows), k.held, k.moved
}

// keep holds rows, read when moved writes had been counted, unless a write
// has dropped what was kept since.
func (k *keptProjects) keep(rows []spec.ProjectEntry, moved uint64) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.moved == moved {
		k.rows, k.held = slices.Clone(rows), true
	}
}

// drop forgets what is kept: a write has moved the registry.
func (k *keptProjects) drop() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.moved++
	k.rows, k.held = nil, false
}

// Projects is spec.ProjectRows's: what has committed, by name, read from
// the database once and kept until the writer writes the registry again.
func (w *Writer) Projects(ctx context.Context) ([]spec.ProjectEntry, error) {
	rows, ok, moved := w.projects.get()
	if ok {
		return rows, nil
	}
	out, err := w.readProjects(ctx)
	if err == nil {
		w.projects.keep(out, moved)
	}
	return out, err
}

// readProjects is the registry of projects as the database holds it.
func (w *Writer) readProjects(ctx context.Context) (out []spec.ProjectEntry, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT name, roster, registered_at FROM projects ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("read the list of fleets: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var e spec.ProjectEntry
		if err := rows.Scan(&e.Name, &e.File, &e.Registered); err != nil {
			return nil, fmt.Errorf("read the list of fleets: %w", err)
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
	defer w.projects.drop()
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO projects (name, roster, registered_at) VALUES (?, ?, ?)
			ON CONFLICT (name) DO UPDATE SET roster = excluded.roster, registered_at = excluded.registered_at`,
			e.Name, e.File, e.Registered.UTC())
		if err != nil {
			return fmt.Errorf("register the fleet %s: %w", e.Name, refusedRow(err))
		}
		return nil
	})
}

// ForgetProject is spec.ProjectRows's: the row of name dropped, and whether
// it was there.
func (w *Writer) ForgetProject(ctx context.Context, name string) (bool, error) {
	defer w.projects.drop()
	return w.queueDropped(ctx, `DELETE FROM projects WHERE name = ?`, name, "forget the fleet "+name)
}

// queueDropped removes the row of name by statement, and is whether there was
// one; doing says what failed. A slow write is said as its caller's (caller).
// With an error the write may still run, so gone is then not read.
func (w *Writer) queueDropped(ctx context.Context, statement, name, doing string) (bool, error) {
	var gone bool
	err := w.queueAnswered(ctx, "", &gone, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, statement, name)
		if err != nil {
			return fmt.Errorf("%s: %w", doing, err)
		}
		n, err := res.RowsAffected()
		gone = n > 0
		return err
	})
	if err != nil {
		return false, err
	}
	return gone, nil
}
