//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// OpenFleet opens fleet's own store, at paths.Dirs.FleetDatabase, making
// its folder where it is missing. Each fleet's record is its own file, and
// every table of a fleet sits in it, whichever role writes the table: a
// store opened for one fleet holds no row of another's.
func OpenFleet(ctx context.Context, d paths.Dirs, fleet string) (*Store, error) {
	p, err := d.FleetDatabase(fleet)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return nil, fmt.Errorf("make the folder of %s's database: %w", fleet, err)
	}
	return Open(ctx, p)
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
