//go:build cgo

package store

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fleet's restore whose line can't be made moves nothing: the database is
// the one that was there, and no copy is left beside it. The backup is one
// from before the holds had a table, which a restore that goes on gives it.
//
// What it costs when this fails: a restored fleet whose history does not say
// so, or an old backup that can't be restored.
func TestAFleetsRestoreMovesNothingUntilItsLineIsIn(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	path, backup := filepath.Join(dir, "fleet.duckdb"), filepath.Join(dir, "backup.duckdb")
	w, err := OpenWriter(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Backup(t.Context(), backup); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(w.Claim(t.Context(), "since", "field", "value", "test", spec.Unknown), w.Close()); err != nil {
		t.Fatal(err)
	}
	was, files := shape(t, path), names(t, dir)

	of := FleetRestore{Project: "acme", Machine: "box", Backup: backup, Path: path, At: time.Unix(0, 0)}
	noLine := errors.New("no line")
	kept, err := RestoreFleet(t.Context(), of, func([]spec.StopHold, error) ([]byte, error) { return nil, noLine })
	if !errors.Is(err, noLine) || kept != "" {
		t.Fatalf("a restore with no line: kept %q, %v", kept, err)
	}
	if got := shape(t, path); !slices.Equal(got, was) {
		t.Errorf("the database is\n%v\nwant it as it was\n%v", got, was)
	}
	if got := names(t, dir); !slices.Equal(got, files) {
		t.Errorf("the folder holds %v, want %v", got, files)
	}

	line := []byte(`{"machine":"box","at":"2026-01-01T00:00:00Z","project":"acme","action":"gap"}`)
	if _, err := RestoreFleet(t.Context(), of, func([]spec.StopHold, error) ([]byte, error) { return line, nil }); err != nil {
		t.Fatal(err)
	}
	again, err := OpenWriter(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = again.Close() })
	if held, err := again.Holds(t.Context(), "acme"); err != nil || len(held) != 0 {
		t.Errorf("the restored database's holds: %v, %v", held, err)
	}
}
