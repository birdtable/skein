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

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/schema/record"
)

// HasFleet is whether fleet has a database under d. It creates nothing.
func HasFleet(d paths.Dirs, fleet string) (bool, error) {
	p, err := d.FleetDatabase(fleet)
	if err != nil {
		return false, err
	}
	if _, err := os.Stat(p); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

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

// scopeOf is whose t is: the machine's when the record says so (sends, of
// every fleet the machine hosts) or its key holds no fleet's name, project,
// as machine_room's, a holding of the machine's memory, a job slot or a
// login, whichever fleet the holder is of, and engine_runs'; a fleet's
// otherwise.
func scopeOf(t record.Table) scope {
	if !t.Machine && slices.Contains(t.PrimaryKey, "project") {
		return fleetScope
	}
	return machineScope
}

// written are the record's tables, other than live ones, a database of sc
// holds beside its live tables: those the Writer has a write for. content is
// written with the event that names it, and the machine's events name none;
// checkpoints and the tables after it, with the facts of a fleet's files
// (PutFacts).
func written(sc scope) []string {
	if sc == machineScope {
		return []string{"events"}
	}
	return []string{"decisions", "events", "content", "messages", "checkpoints", "sessions", "steps", "api_calls", "tool_calls",
		"received", "backgrounds", "starts", "compactions", "failures", "session_totals", "work", "outcomes", "artifacts",
		"job_takes", "now_lines", "now_work"}
}

// liveTables are the CREATE TABLE statements of the record's live tables
// (schema/record, kind live) of sc, and of written's too, as schema/ddl renders them for DuckDB,
// each made only where it is missing: what is so now for a fleet or for the
// machine, written over as it changes. A table that already exists is kept as it is; a column the
// record adds later is a migration, not made here. A live table rendered
// with a sequence or an index is refused, since neither is made only where
// missing by this step.
func liveTables(sc scope) ([]string, error) {
	var out []string
	for _, t := range record.Tables() {
		live := t.Kind == record.Live && scopeOf(t) == sc
		if !live && !slices.Contains(written(sc), t.Name) {
			continue
		}
		s, err := recordTable(t.Name)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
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
	if sc == fleetScope {
		sources, serr := sourcesTable()
		if serr != nil {
			return serr
		}
		stmts = append(stmts, sources)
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
// of the machine and the events no fleet holds (liveTables), and no fleet's.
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
