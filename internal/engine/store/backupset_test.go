//go:build cgo

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fileBacker writes a made-up backup, or fails with err.
type fileBacker struct{ err error }

func (b fileBacker) Backup(_ context.Context, dest string) error {
	if b.err != nil {
		return b.err
	}
	return os.WriteFile(dest, []byte("whole"), 0o600)
}

// names is what folder holds, in order.
func names(t *testing.T, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	return got
}

// Backups past keep go, oldest first, and only the database's own: another
// database's, one whose name starts the same, and a file named by hand all
// stay. A backup that fails removes nothing, and the one just made stays
// though the clock put it before the others.
//
// What it costs when this fails: a folder that fills the disk, or a backup,
// or a person's own file, removed.
func TestOnlyADatabasesOwnBackupsPastKeepAreRemoved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	folder := isolate.TempDir(t)
	others := []string{
		"acme-2-20261201T000000Z.duckdb",
		"acme-before-the-move.duckdb",
		"tidy-20261201T000000Z.duckdb",
	}
	for _, name := range others {
		if err := os.WriteFile(filepath.Join(folder, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	day := func(d int) time.Time { return time.Date(2026, 12, d, 6, 0, 0, 0, time.UTC) }
	for d := 2; d <= 4; d++ {
		if _, err := BackupInto(ctx, fileBacker{}, folder, "acme", day(d), 2); err != nil {
			t.Fatal(err)
		}
	}
	want := slices.Sorted(slices.Values(append([]string{"acme-20261203T060000Z.duckdb", "acme-20261204T060000Z.duckdb"}, others...)))
	if got := names(t, folder); !slices.Equal(got, want) {
		t.Fatalf("after three backups keeping 2 the folder holds %q, want %q", got, want)
	}

	failed := errors.New("the disk is full")
	if _, err := BackupInto(ctx, fileBacker{err: failed}, folder, "acme", day(5), 1); !errors.Is(err, failed) {
		t.Errorf("a failed backup: %v, want its own error", err)
	}
	if got := names(t, folder); !slices.Equal(got, want) {
		t.Errorf("a failed backup left %q, want %q", got, want)
	}
	if _, err := BackupInto(ctx, fileBacker{}, folder, "acme", day(5), 0); err == nil {
		t.Error("keep 0 was taken")
	}

	made, err := BackupInto(ctx, fileBacker{}, folder, "acme", day(1), 1)
	if err != nil {
		t.Fatal(err)
	}
	found, err := Backups(folder, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].Path != made || !found[0].At.Equal(day(1)) {
		t.Errorf("keeping 1, with the clock gone back, the backups are %v, want %s alone", found, made)
	}
}

// The folder backups go in is made where it is missing.
//
// What it costs when this fails: the first backup of a machine fails until a
// person makes the folder by hand.
func TestABackupMakesItsFolder(t *testing.T) {
	t.Parallel()
	folder := filepath.Join(isolate.TempDir(t), "set", "backups")
	made, err := BackupInto(context.Background(), fileBacker{}, folder, "acme", time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC), 1)
	if err != nil || filepath.Dir(made) != folder {
		t.Fatalf("into a folder that is not there: %q, %v", made, err)
	}
}
