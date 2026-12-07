//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// OpenFleet opens fleet's own store, at paths.Dirs.FleetDatabase, making
// its folder where it is missing. Each fleet's record is its own file, and
// every table of a fleet sits in it, whichever role writes the table: a
// store opened for one fleet holds no row of another's. It holds the
// record's live tables of a fleet and the fact tables the Writer writes
// (liveTables), made where they are missing.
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
	if err := makeLive(ctx, s.db, fleetScope); err != nil {
		return nil, errors.Join(fmt.Errorf("make %s's live tables: %w", fleet, err), s.Close())
	}
	return s, nil
}

// A scope is whose a live table is: a fleet's, or the machine's.
type scope bool

const (
	fleetScope   scope = false
	machineScope scope = true
)

// scopeOf is whose t is: a fleet's when its key holds the fleet's name,
// project; the machine's when it does not, as machine_room's, a holding of
// the machine's memory, a job slot or a login, whichever fleet the holder
// is of.
func scopeOf(t record.Table) scope {
	if slices.Contains(t.PrimaryKey, "project") {
		return fleetScope
	}
	return machineScope
}

// written are the record's fact tables a fleet's database holds beside its
// live tables: those the Writer has a write for.
func written() []string { return []string{"events"} }

// liveTables are the CREATE TABLE statements of the record's live tables
// (schema/record, kind live) of sc, and for a fleet of written's too, as schema/ddl renders them for DuckDB,
// each made only where it is missing: what is so now for a fleet or for the
// machine, written over as it changes. A table that already exists is kept as it is; a column the
// record adds later is a migration, not made here. A live table rendered
// with a sequence or an index is refused, since neither is made only where
// missing by this step.
func liveTables(sc scope) ([]string, error) {
	var out []string
	for _, t := range record.Tables() {
		live := t.Kind == record.Live && scopeOf(t) == sc
		if !live && (sc != fleetScope || !slices.Contains(written(), t.Name)) {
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
		return nil, fmt.Errorf("the record holds no live table of the %s", map[scope]string{fleetScope: "fleet", machineScope: "machine"}[sc])
	}
	return out, nil
}

// makeLive makes sc's live tables in db where they are missing, in one
// transaction: all of them, or none.
func makeLive(ctx context.Context, db *sql.DB, sc scope) (err error) {
	stmts, err := liveTables(sc)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if rerr := tx.Rollback(); !errors.Is(rerr, sql.ErrTxDone) {
			err = errors.Join(err, rerr)
		}
	}()
	for _, q := range stmts {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// A Machine is the machine's own database, at paths.Dirs.MachineDatabase,
// opened as a fleet's is, extensions off. It holds the record's live tables
// of the machine (liveTables), and no fleet's.
type Machine struct {
	path string
	db   *sql.DB
}

// OpenMachine opens the machine's database, making it, its folder and its
// live tables where they are missing.
func OpenMachine(ctx context.Context, d paths.Dirs) (*Machine, error) {
	p, err := d.MachineDatabase()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return nil, fmt.Errorf("make the folder of the machine's database: %w", err)
	}
	db, err := connect(ctx, p)
	if err != nil {
		return nil, err
	}
	if err := makeLive(ctx, db, machineScope); err != nil {
		return nil, errors.Join(fmt.Errorf("make the machine's live tables in %s: %w", p, err), db.Close())
	}
	return &Machine{path: p, db: db}, nil
}

// Path is where the machine's database sits.
func (m *Machine) Path() string { return m.path }

// Close closes the machine's database.
func (m *Machine) Close() error { return m.db.Close() }
