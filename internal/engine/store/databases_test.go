//go:build cgo

package store

import (
	"context"
	"database/sql"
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

// A fleet's database holds the record's live tables, each with the
// record's columns in its order, made once: a reopen makes nothing again
// and keeps the rows, and a table's key is enforced. A fleet opened with its
// writer has them too, and the machine's database holds none of them.
//
// What it costs when this fails: the Engine writes an agent's state into a
// fleet whose database has no table for it, or a reopen loses what the last
// one wrote.
func TestAFleetsDatabaseHoldsTheLiveTables(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	d := paths.Dirs{State: isolate.TempDir(t)}
	acme, err := OpenFleet(ctx, d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	live := 0
	for _, tb := range record.Tables() {
		if tb.Kind != record.Live {
			continue
		}
		live++
		var want []string
		for _, c := range tb.Columns {
			want = append(want, c.Name)
		}
		if got := columnsOf(t, acme.db, tb.Name); !slices.Equal(got, want) {
			t.Errorf("%s has the columns %v, the record's are %v", tb.Name, got, want)
		}
	}
	if live != 5 {
		t.Errorf("the record holds %d live tables, want 5", live)
	}
	insert := `INSERT INTO agent_state (project, agent, machine, state, launcher, since, seen_at) VALUES ('acme', 'hub', 'box', 'running', 'tmux', now(), now())`
	if _, err := acme.db.ExecContext(ctx, insert); err != nil {
		t.Fatal(err)
	}
	if _, err := acme.db.ExecContext(ctx, insert); err == nil {
		t.Error("a second row for acme's hub was taken: agent_state's key is not enforced")
	}
	if err := acme.Close(); err != nil {
		t.Fatal(err)
	}
	acme, err = OpenFleet(ctx, d, "acme")
	if err != nil {
		t.Fatalf("a reopen of a fleet's database with its live tables: %v", err)
	}
	t.Cleanup(func() { _ = acme.Close() })
	var n int
	if err := acme.db.QueryRowContext(ctx, "SELECT count(*) FROM agent_state").Scan(&n); err != nil || n != 1 {
		t.Errorf("after a reopen agent_state holds %d rows (%v), want the one written before", n, err)
	}

	tidy, err := OpenFleetWriter(ctx, d, "tidy")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tidy.Close() })
	if got := columnsOf(t, tidy.s.db, "machine_room"); len(got) == 0 {
		t.Error("a fleet opened with its writer has no machine_room")
	}

	m, err := OpenMachine(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	if got := columnsOf(t, m.db, "agent_state"); len(got) != 0 {
		t.Errorf("the machine's database holds agent_state %v, a fleet's table", got)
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
