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
	"time"

	"github.com/birdtable/go-sql/migrate"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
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
// store's tables (schema), the record's live tables of a fleet and the fact
// tables the Writer writes (liveTables), stepped to the record's version
// (steps), a copy of one already there kept first (openLive). A database a
// newer skein wrote is refused with ErrNewer.
func OpenFleet(ctx context.Context, d paths.Dirs, fleet string) (*Store, error) {
	return OpenFleetOn(ctx, d, fleet, spec.FleetShare())
}

// OpenFleetOn is OpenFleet, the database run on share.
func OpenFleetOn(ctx context.Context, d paths.Dirs, fleet string, share spec.DatabaseShare) (*Store, error) {
	p, err := d.FleetDatabase(fleet)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return nil, fmt.Errorf("make the folder of %s's database: %w", fleet, err)
	}
	all, err := steps(fleetScope)
	if err != nil {
		return nil, err
	}
	db, hot, err := openLive(ctx, p, share, fleetScope, all)
	if err != nil {
		return nil, fmt.Errorf("open %s's database at %s: %w", fleet, p, err)
	}
	return &Store{db: db, hot: hot}, nil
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
// (PutFacts); database_sizes, the machine's measure of each database.
// tool_kinds is made with its seed, record.ToolKinds (seedToolKinds), so the
// usage read's kind_tokens_v, which joins it, classes Claude Code's own
// tools, and a tool the seed does not class reads as unclassed.
func written(sc scope) []string {
	if sc == machineScope {
		return []string{"events", "database_sizes"}
	}
	return []string{"decisions", "events", "content", "messages", "checkpoints", "sessions", "steps", "api_calls", "tool_calls",
		"received", "backgrounds", "starts", "compactions", "failures", "session_totals", "work", "outcomes", "artifacts",
		"job_takes", "now_lines", "now_work", "tool_kinds"}
}

// liveTables are the CREATE TABLE statements of the record's live tables
// (schema/record, kind live) of sc, and of written's too, as schema/ddl renders them for DuckDB,
// each made only where it is missing: what is so now for a fleet or for the
// machine, written over as it changes. A table that already exists is kept as it is; a column the
// record adds later is a migration, not made here. A live table rendered
// with a sequence or an index is refused (recordTable).
func liveTables(sc scope, step int) ([]string, error) {
	var out []string
	for _, t := range record.Tables() {
		live := t.Kind == record.Live && scopeOf(t) == sc
		if !live && !slices.Contains(written(sc), t.Name) || madeAtStep(t.Name) != step {
			continue
		}
		s, err := recordTable(t.Name)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if len(out) == 0 && step == 1 {
		return nil, fmt.Errorf("the record holds no live table of the %s", map[scope]string{fleetScope: "fleet", machineScope: "machine"}[sc])
	}
	return out, nil
}

// makeLive steps db through all, the steps of sc (stepUp), then seeds a
// fleet's tool_kinds (seedToolKinds) in one transaction of its own.
func makeLive(ctx context.Context, db *sql.DB, sc scope, all []migrate.Step) (err error) {
	if err := stepUp(ctx, db, all); err != nil {
		return err
	}
	if sc != fleetScope {
		return nil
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
	if err := seedToolKinds(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// seedToolKinds writes record.ToolKinds into tool_kinds in tx, a tool
// already there kept as it is, so each open of a fleet's database, its first
// or not, leaves one row a tool.
func seedToolKinds(ctx context.Context, tx *sql.Tx) error {
	for _, k := range record.ToolKinds() {
		if _, err := tx.ExecContext(ctx, `INSERT INTO tool_kinds (tool, kind) VALUES (?, ?) ON CONFLICT DO NOTHING`, k.Tool, k.Kind); err != nil {
			return fmt.Errorf("seed tool_kinds with %s: %w", k.Tool, err)
		}
	}
	return nil
}

// A Machine is the machine's own database, at paths.Dirs.MachineDatabase,
// opened as a fleet's is, extensions off. It holds the record's live tables
// of the machine and the events no fleet holds (liveTables), and no fleet's.
type Machine struct {
	path string
	db   *sql.DB
	hot  *preparing
}

// OpenMachine opens the machine's database, making it, its folder and its
// live tables where they are missing, stepped to the record's version
// (steps). A database a newer skein wrote is refused with ErrNewer.
func OpenMachine(ctx context.Context, d paths.Dirs) (*Machine, error) {
	return OpenMachineOn(ctx, d, spec.MachineShare())
}

// OpenMachineOn is OpenMachine, the database run on share.
func OpenMachineOn(ctx context.Context, d paths.Dirs, share spec.DatabaseShare) (*Machine, error) {
	p, err := d.MachineDatabase()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return nil, fmt.Errorf("make the folder of the machine's database: %w", err)
	}
	all, err := steps(machineScope)
	if err != nil {
		return nil, err
	}
	db, hot, err := openLive(ctx, p, share, machineScope, all)
	if err != nil {
		return nil, fmt.Errorf("open the machine's database at %s: %w", p, err)
	}
	return &Machine{path: p, db: db, hot: hot}, nil
}

// Path is where the machine's database sits.
func (m *Machine) Path() string { return m.path }

// Close closes the machine's database as Store's Close does.
func (m *Machine) Close() error { return closeBounded(m.hot.path, m.hot.within(), m.db) }

var _ spec.DatabaseSizes = (*Writer)(nil)

// PutDatabaseSize is spec.DatabaseSizes', on database_sizes: an unread
// size is NULL with its reason.
func (w *Writer) PutDatabaseSize(ctx context.Context, s spec.DatabaseSize) error {
	if err := s.Check(); err != nil {
		return err
	}
	bytes := sql.NullInt64{Int64: s.Bytes, Valid: s.Unread == ""}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO database_sizes (machine, database, day, measured_at, bytes, unread)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (machine, database, day) DO UPDATE SET
			measured_at = excluded.measured_at, bytes = excluded.bytes, unread = excluded.unread`,
			s.Machine, s.Database, s.Day.UTC(), s.MeasuredAt.UTC(), bytes, null(s.Unread))
		if err != nil {
			return fmt.Errorf("record the size of %s on %s: %w", s.Database, s.Day.Format(time.DateOnly), refusedRow(err))
		}
		return nil
	})
}

// DatabaseSizes is spec.DatabaseSizes', read from the database directly:
// what has committed.
func (w *Writer) DatabaseSizes(ctx context.Context, machine string, since time.Time) (out []spec.DatabaseSize, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT database, day, measured_at, bytes, unread FROM database_sizes
		WHERE machine = ? AND day >= ? ORDER BY database, day`, machine, spec.SizeDay(since))
	if err != nil {
		return nil, fmt.Errorf("read the databases' sizes on %s: %w", machine, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		s := spec.DatabaseSize{Machine: machine}
		var bytes sql.NullInt64
		var unread sql.NullString
		if err := rows.Scan(&s.Database, &s.Day, &s.MeasuredAt, &bytes, &unread); err != nil {
			return nil, fmt.Errorf("read the databases' sizes on %s: %w", machine, err)
		}
		s.Day, s.MeasuredAt, s.Bytes, s.Unread = s.Day.UTC(), s.MeasuredAt.UTC(), bytes.Int64, unread.String
		if !bytes.Valid && s.Unread == "" {
			s.Unread = "no size was kept"
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// FileSize is the bytes the database at path takes on disk: its file and
// its write-ahead log, where it has one.
func FileSize(path string) (int64, error) {
	file, wal, err := FileSizes(path)
	return file + wal, err
}
