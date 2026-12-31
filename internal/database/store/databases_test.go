//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/schema/record"
)

// Each fleet's record is its own file in its own folder, and the machine's
// database a third, beside none of them: a fact put for acme is not read
// from tidy, and acme's is there again after a close.
//
// What it costs when this fails: one fleet reads another's record, or two
// fleets write one file.
func TestEachFleetKeepsItsOwnDatabaseAndTheMachineItsOwn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	d := paths.Dirs{State: isolate.TempDir(t)}
	at := time.Date(2026, 11, 1, 6, 0, 0, 0, time.UTC)

	acme, err := OpenFleet(ctx, d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := acme.Put(ctx, []spec.Fact{{Entity: "acme:hub", Field: "state", Value: "idle", Source: "claude", At: at}}, "claude", "c1"); err != nil {
		t.Fatal(err)
	}
	if err := acme.Close(); err != nil {
		t.Fatal(err)
	}
	tidy, err := OpenFleet(ctx, d, "tidy")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tidy.Close() })
	if got := allFacts(t, tidy); len(got) != 0 {
		t.Errorf("tidy's store read %v, acme's rows", got)
	}
	acme, err = OpenFleet(ctx, d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = acme.Close() })
	if got := allFacts(t, acme); len(got) != 1 || got[0][0] != "acme:hub" {
		t.Errorf("acme's store after a reopen read %v, want its one fact", got)
	}

	m, err := OpenMachine(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	var autoload bool
	if err := m.db.QueryRowContext(ctx, "SELECT current_setting('autoload_known_extensions')").Scan(&autoload); err != nil || autoload {
		t.Errorf("the machine's database has autoload %v (%v), want it off as a fleet's", autoload, err)
	}

	for _, p := range []string{
		filepath.Join(d.State, "acme", "fleet.duckdb"),
		filepath.Join(d.State, "tidy", "fleet.duckdb"),
		filepath.Join(d.State, paths.MachineScope, "machine.duckdb"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("no database at %s: %v", p, err)
		}
		if fi, err := os.Stat(filepath.Dir(p)); err == nil && fi.Mode().Perm() != 0o700 {
			t.Errorf("%s is %v, want only its owner's (0700)", filepath.Dir(p), fi.Mode().Perm())
		}
	}
	if m.Path() != filepath.Join(d.State, paths.MachineScope, "machine.duckdb") {
		t.Errorf("the machine's database says it is at %s", m.Path())
	}

	if _, err := OpenFleet(ctx, d, "../acme"); err == nil {
		t.Error("a fleet named ../acme was given a database")
	}
	if _, err := OpenFleet(ctx, paths.Dirs{}, "acme"); err == nil {
		t.Error("a fleet's database was opened with no state folder")
	}
}

// allFacts is every row of the facts view.
func allFacts(t *testing.T, s *Store) [][]string {
	t.Helper()
	r, err := s.Query(context.Background(), spec.ViewFacts, nil, spec.Page{})
	if err != nil {
		t.Fatal(err)
	}
	return r.Rows
}

// A fleet's database holds the record's live tables of a fleet and its
// events and messages, and the machine's database the machine's live
// tables and its events, each with the record's columns in its order, made once: a reopen
// makes nothing again and keeps the rows, and a table's key is enforced.
// machine_room, account_windows, engine_runs and job_runs, keyed by machine and not by fleet, and
// sends, which the record marks, are the machine's alone; but for events,
// neither database holds a table of the other's.
//
// What it costs when this fails: the Engine writes an agent's state into a
// fleet whose database has no table for it, two fleets each keep their own
// copy of the machine's shared room, or a reopen loses what the last one
// wrote.
func TestTheLiveTablesSitInTheFleetsDatabaseOrTheMachines(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	d := paths.Dirs{State: isolate.TempDir(t)}
	var fleets, machines []record.Table
	for _, tb := range record.Tables() {
		switch {
		case tb.Name == "events", tb.Name == "decisions", tb.Name == "messages", tb.Name == "sources": // what the Writer writes: the fleet's
			fleets = append(fleets, tb)
		case tb.Kind != record.Live:
		case tb.Name == "machine_room", tb.Name == "sends", tb.Name == "engine_runs", tb.Name == "job_runs", tb.Name == "engine_fleets", tb.Name == "projects", tb.Name == "upkeep_settings", tb.Name == "account_windows":
			machines = append(machines, tb)
		default:
			fleets = append(fleets, tb)
		}
	}
	if len(fleets) != 30 || len(machines) != 8 {
		t.Fatalf("the record's tables made here are %d of a fleet and %d of the machine, want its 26 live ones with events, decisions, messages and sources, and machine_room, sends, engine_runs, job_runs, engine_fleets, projects, upkeep_settings and account_windows", len(fleets), len(machines))
	}

	acme, err := OpenFleet(ctx, d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	m, err := OpenMachine(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	holds(t, "acme's database", acme.db, fleets, machines)
	i := slices.IndexFunc(fleets, func(tb record.Table) bool { return tb.Name == "events" })
	holds(t, "the machine's database", m.db, append(slices.Clone(machines), fleets[i]), slices.Delete(slices.Clone(fleets), i, i+1))

	for _, c := range []struct {
		db     *sql.DB
		insert string
	}{
		{acme.db, `INSERT INTO agent_state (project, agent, machine, state, launcher, since, seen_at) VALUES ('acme', 'hub', 'box', 'running', 'tmux', now(), now())`},
		{m.db, `INSERT INTO machine_room (machine, resource, holder, project, amount, since) VALUES ('box', 'job_slot', 'check', 'acme', 1, now())`},
	} {
		if _, err := c.db.ExecContext(ctx, c.insert); err != nil {
			t.Fatal(err)
		}
		if _, err := c.db.ExecContext(ctx, c.insert); err == nil {
			t.Errorf("a second row was taken: the key is not enforced: %s", c.insert)
		}
	}
	if err := errors.Join(acme.Close(), m.Close()); err != nil {
		t.Fatal(err)
	}
	acme, err = OpenFleet(ctx, d, "acme")
	if err != nil {
		t.Fatalf("a reopen of a fleet's database with its live tables: %v", err)
	}
	t.Cleanup(func() { _ = acme.Close() })
	m, err = OpenMachine(ctx, d)
	if err != nil {
		t.Fatalf("a reopen of the machine's database with its live tables: %v", err)
	}
	t.Cleanup(func() { _ = m.Close() })
	for _, c := range []struct {
		db    *sql.DB
		table string
	}{{acme.db, "agent_state"}, {m.db, "machine_room"}} {
		var n int
		if err := c.db.QueryRowContext(ctx, "SELECT count(*) FROM "+c.table).Scan(&n); err != nil || n != 1 {
			t.Errorf("after a reopen %s holds %d rows (%v), want the one written before", c.table, n, err)
		}
	}

	tidy, err := OpenFleetWriter(ctx, d, "tidy")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tidy.Close() })
	holds(t, "tidy's database, opened with its writer", tidy.s.db, fleets, machines)
}

// holds checks that db holds each of want with the record's columns in its
// order, and none of not.
func holds(t *testing.T, name string, db *sql.DB, want, not []record.Table) {
	t.Helper()
	for _, tb := range want {
		var cols []string
		for _, c := range tb.Columns {
			cols = append(cols, c.Name)
		}
		if got := columnsOf(t, db, tb.Name); !slices.Equal(got, cols) {
			t.Errorf("%s: %s has the columns %v, the record's are %v", name, tb.Name, got, cols)
		}
	}
	for _, tb := range not {
		if got := columnsOf(t, db, tb.Name); len(got) != 0 {
			t.Errorf("%s holds %s, which is not its table", name, tb.Name)
		}
	}
}

// columnsOf is table's columns in db, in their order; none when there is
// no such table.
func columnsOf(t *testing.T, db *sql.DB, table string) []string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(),
		"SELECT column_name FROM information_schema.columns WHERE table_name = ? ORDER BY ordinal_position", table)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// A fleet's database is made with tool_kinds' seed: kind_tokens_v's join
// classes Bash as run and leaves a tool the seed does not name unclassed,
// and a second open writes no tool twice.
//
// What it costs when this fails: skein fleet usage and the view put every tool's
// tokens under unclassed, or count a tool's kind twice after a restart.
func TestAFleetDatabaseIsMadeWithToolKindsSeed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	d := paths.Dirs{State: isolate.TempDir(t)}
	for range 2 {
		s, err := OpenFleet(ctx, d, "acme")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	s, err := OpenFleet(ctx, d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	for tool, want := range map[string]string{"Bash": "run", "Frobnicate": "unclassed"} {
		var got string
		err := s.db.QueryRowContext(ctx, `SELECT CASE WHEN k.tool IS NULL THEN 'unclassed' ELSE k.kind END
			FROM (SELECT ? AS tool) c LEFT JOIN tool_kinds k ON k.tool = c.tool`, tool).Scan(&got)
		if err != nil || got != want {
			t.Errorf("%s is %q (%v), want %q", tool, got, err, want)
		}
	}
	var rows, tools int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*), count(DISTINCT tool) FROM tool_kinds`).Scan(&rows, &tools); err != nil {
		t.Fatal(err)
	}
	if want := len(record.ToolKinds()); rows != want || tools != want {
		t.Errorf("tool_kinds after three opens holds %d rows of %d tools, want %d of each", rows, tools, want)
	}
}
