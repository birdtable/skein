//go:build cgo

package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// copyOf is the name of the copy at path, and closes it again.
func copyOf(t *testing.T, path string) string {
	t.Helper()
	w, err := OpenWriter(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	name := w.CopyName()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return name
}

// A database keeps its copy's name when it is opened again, and a restore
// gives another, the machine's and a fleet's alike, also one from a backup of
// the very copy it replaces.
//
// What it costs when this fails: a write sent before a restore is stored in
// the restored database, or every write is refused after a plain restart.
func TestARestoreGivesTheDatabaseAnotherCopysName(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	path, backup := filepath.Join(dir, "a.duckdb"), filepath.Join(dir, "backup.duckdb")
	w, err := OpenWriter(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	first := w.CopyName()
	if err := w.Backup(t.Context(), backup); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if again := copyOf(t, path); first == "" || again != first {
		t.Fatalf("opened again the copy is %q, want %q still", again, first)
	}

	at := time.Unix(0, 0)
	if _, err := Restore(t.Context(), backup, path, at); err != nil {
		t.Fatal(err)
	}
	second := copyOf(t, path)
	line := []byte(`{"machine":"box","at":"2026-01-01T00:00:00Z","project":"acme","action":"gap"}`)
	fleets := FleetRestore{Project: "acme", Machine: "box", Backup: backup, Path: path, At: at.Add(time.Second)}
	if _, err := RestoreFleet(t.Context(), fleets, func(Restored) ([]byte, error) { return line, nil }); err != nil {
		t.Fatal(err)
	}
	third := copyOf(t, path)
	if second == first || third == first || third == second || copyOf(t, path) != third {
		t.Errorf("the copies are named %q, then after each restore %q and %q", first, second, third)
	}
}
