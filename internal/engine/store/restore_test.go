//go:build cgo

package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

func TestARestorePutsTheBackupInPlaceAndKeepsWhatItReplaced(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	database, backup := filepath.Join(dir, "fleet.duckdb"), filepath.Join(dir, "backup.duckdb")
	w, err := OpenWriter(t.Context(), database)
	if err != nil {
		t.Fatal(err)
	}
	claim := func(entity string) {
		t.Helper()
		if err := w.Claim(t.Context(), entity, "field", "value", "test", spec.Unknown); err != nil {
			t.Fatal(err)
		}
	}
	claim("before")
	if err := w.Backup(t.Context(), backup); err != nil {
		t.Fatal(err)
	}
	claim("since")
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	then, now := shape(t, backup), shape(t, database)
	if slices.Equal(then, now) {
		t.Fatal("the write after the backup shows in no table")
	}
	bytes, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}

	kept, err := Restore(t.Context(), backup, database, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got := shape(t, database); !slices.Equal(got, then) {
		t.Errorf("the restored database is not the backup:\n%v\nwant\n%v", got, then)
	}
	if got := shape(t, kept); !slices.Equal(got, now) {
		t.Errorf("the kept database is not the one replaced:\n%v\nwant\n%v", got, now)
	}
	if after, err := os.ReadFile(backup); err != nil || !slices.Equal(after, bytes) {
		t.Errorf("the backup was written to: %v", err)
	}
	if _, err := os.Lstat(database + restorePart); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the restore's copy is left: %v", err)
	}
}

func TestARestoreFromNoDatabaseChangesNothing(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	database, backup := filepath.Join(dir, "fleet.duckdb"), filepath.Join(dir, "backup.duckdb")
	for path, text := range map[string]string{database: "the database", database + ".wal": "its log", backup: "no database"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if kept, err := Restore(t.Context(), backup, database, time.Unix(0, 0)); err == nil || kept != "" {
		t.Fatalf("restored from a file that is no database: kept %q, %v", kept, err)
	}
	if got := names(t, dir); !slices.Equal(got, []string{"backup.duckdb", "fleet.duckdb", "fleet.duckdb.wal"}) {
		t.Errorf("the folder holds %v", got)
	}
	if got, err := os.ReadFile(database); err != nil || string(got) != "the database" {
		t.Errorf("the database is %q, %v", got, err)
	}
}

// failing is a restore's last step on a full disk.
func failing(string, string) error { return errors.New("no room") }

// copyOpen copies a file of an open database, as a hard stop would leave it.
func copyOpen(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// What it costs when this fails: a restore that did not happen, and the old
// database back without its latest writes.
func TestARestoreThatFailsAtTheEndLosesNothing(t *testing.T) {
	t.Parallel()
	dir, stopped := isolate.TempDir(t), isolate.TempDir(t)
	live, backup := filepath.Join(dir, "live.duckdb"), filepath.Join(dir, "backup.duckdb")
	w, err := OpenWriter(t.Context(), live)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Backup(t.Context(), backup); err != nil {
		t.Fatal(err)
	}
	if err := w.Claim(t.Context(), "since", "field", "value", "test", spec.Unknown); err != nil {
		t.Fatal(err)
	}
	database := filepath.Join(stopped, "fleet.duckdb")
	copyOpen(t, live, database)
	copyOpen(t, live+".wal", database+".wal")
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	if kept, err := restore(t.Context(), backup, database, time.Unix(0, 0), failing); err == nil || kept != "" {
		t.Fatalf("a restore whose last step failed: kept %q, %v", kept, err)
	}
	if got, want := shape(t, database), shape(t, live); !slices.Equal(got, want) {
		t.Errorf("the database lost writes:\n%v\nwant\n%v", got, want)
	}
	if got := names(t, stopped); !slices.Equal(got, []string{"fleet.duckdb"}) {
		t.Errorf("the folder holds %v", got)
	}

	// One that does not open keeps its log beside it, as it was.
	for path, text := range map[string]string{database: "damaged", database + ".wal": "its log"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := restore(t.Context(), backup, database, time.Unix(0, 0), failing); err == nil {
		t.Fatal("a restore whose last step failed said it did not")
	}
	if got, err := os.ReadFile(database + ".wal"); err != nil || string(got) != "its log" {
		t.Errorf("the log is %q, %v", got, err)
	}
	if got := names(t, stopped); !slices.Equal(got, []string{"fleet.duckdb", "fleet.duckdb.wal"}) {
		t.Errorf("the folder holds %v", got)
	}
}
