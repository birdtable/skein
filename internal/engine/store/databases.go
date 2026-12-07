//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// OpenFleet opens fleet's own store, at paths.Dirs.FleetDatabase, making
// its folder where it is missing. Each fleet's record is its own file, and
// every table of a fleet sits in it, whichever role writes the table: a
// store opened for one fleet holds no row of another's. It holds the
// record's live tables (liveTables), made where they are missing.
func OpenFleet(ctx context.Context, d paths.Dirs, fleet string) (*Store, error) {
	p, err := d.FleetDatabase(fleet)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return nil, fmt.Errorf("make the folder of %s's database: %w", fleet, err)
	}
	s, err := Open(ctx, p)
	if err != nil {
		return nil, err
	}
	if err := s.makeLive(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("make %s's live tables: %w", fleet, err), s.Close())
	}
	return s, nil
}

// OpenFleetWriter opens fleet's own store as OpenFleet does, its live
// tables made where missing, and starts its one writer: the way a role
// writes a fleet's rows, every write made by the writer's goroutine.
func OpenFleetWriter(ctx context.Context, d paths.Dirs, fleet string) (*Writer, error) {
	s, err := OpenFleet(ctx, d, fleet)
	if err != nil {
		return nil, err
	}
	w := newWriter(context.WithoutCancel(ctx), s)
	go w.run()
	return w, nil
}

// liveTables are the CREATE TABLE statements of the record's live tables
// (schema/record, kind live) as schema/ddl renders them for DuckDB, each
// made only where it is missing: what is so now for a fleet, written over as
// it changes. A table that already exists is kept as it is; a column the
// record adds later is a migration, not made here. A live table rendered
// with a sequence or an index is refused, since neither is made only where
// missing by this step.
func liveTables() ([]string, error) {
	var out []string
	for _, t := range record.Tables() {
		if t.Kind != record.Live {
			continue
		}
		s, err := ddl.Render(ddl.DuckDB, []record.Table{t})
		if err != nil {
			return nil, err
		}
		s = strings.TrimSpace(s)
		head := "CREATE TABLE " + t.Name + " ("
		if !strings.HasPrefix(s, head) || strings.Count(s, "CREATE ") != 1 {
			return nil, fmt.Errorf("the live table %s renders as more than one CREATE TABLE: %.60q", t.Name, s)
		}
		out = append(out, "CREATE TABLE IF NOT EXISTS "+strings.TrimPrefix(s, "CREATE TABLE "))
	}
	if len(out) == 0 {
		return nil, errors.New("the record holds no live table")
	}
	return out, nil
}

// makeLive makes the live tables in s where they are missing, in one
// transaction.
func (s *Store) makeLive(ctx context.Context) error {
	stmts, err := liveTables()
	if err != nil {
		return err
	}
	return s.commit(ctx, []write{func(ctx context.Context, tx *sql.Tx) error {
		for _, q := range stmts {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		return nil
	}})[0]
}

// A Machine is the machine's own database, at paths.Dirs.MachineDatabase,
// opened as a fleet's is, extensions off; it holds no fleet's rows and, so
// far, no table.
type Machine struct {
	path string
	db   *sql.DB
}

// OpenMachine opens the machine's database, making it and its folder where
// they are missing.
func OpenMachine(ctx context.Context, d paths.Dirs) (*Machine, error) {
	p, err := d.MachineDatabase()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return nil, fmt.Errorf("make the folder of the machine's database: %w", err)
	}
	db, err := connect(p)
	if err != nil {
		return nil, err
	}
	// sql.OpenDB opens nothing until asked: a ping makes the file now, so a
	// database that cannot be made fails here and not at its first use.
	if err := db.PingContext(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("open the machine's database at %s: %w", p, err), db.Close())
	}
	return &Machine{path: p, db: db}, nil
}

// Path is where the machine's database sits.
func (m *Machine) Path() string { return m.path }

// Close closes the machine's database.
func (m *Machine) Close() error { return m.db.Close() }
