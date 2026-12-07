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
