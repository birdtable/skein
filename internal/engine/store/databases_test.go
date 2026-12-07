//go:build cgo

package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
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
