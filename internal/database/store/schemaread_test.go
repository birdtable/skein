//go:build cgo

package store

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A database says the version its last step left it at, and counts the
// tables and views it holds, a view or a table made since among them.
//
// What it costs when this fails: doctor says a database is at a version, or
// holds a layout, that it is not.
func TestADatabaseSaysItsRecordsVersionTablesAndViews(t *testing.T) {
	t.Parallel()
	w, err := OpenFleetWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	all, err := steps(fleetScope)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := w.s.db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names, err := tableNames(t.Context(), tx)
	if err != nil || !slices.Contains(names, "ledger") {
		t.Fatalf("the tables %q, %v", names, err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	want := spec.DatabaseSchema{Version: all[len(all)-1].Version, Tables: len(names)}
	if got, err := w.DatabaseSchema(t.Context()); err != nil || got != want {
		t.Errorf("as opened: %+v, %v, want %+v", got, err, want)
	}
	for _, q := range []string{"CREATE TABLE extra (n BIGINT)", "CREATE VIEW extras AS SELECT n FROM extra", "INSERT INTO migrate_version (version) VALUES (900)"} {
		if _, err := w.s.db.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	want = spec.DatabaseSchema{Version: 900, Tables: len(names) + 1, Views: 1}
	if got, err := w.DatabaseSchema(t.Context()); err != nil || got != want {
		t.Errorf("with a table, a view and a step more: %+v, %v, want %+v", got, err, want)
	}
}
