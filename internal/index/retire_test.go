package index

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"
)

// The hourly upkeep removes each other skein's index that nothing
// has written for keep_days, with its log and its shared memory: the shared
// index.db and an older version's alike. A log a reader left empty is no
// write. It never removes this skein's own, however old, one written within
// the keep, one whose lock its skein holds, or a copy set aside for a
// person. It leaves every lock file, the retired ones' too, as go-files lock
// does: removing one races every process that has it open.
// The held lock is another process's, taken through go-files lock as the
// index takes it.
//
// What it costs when this fails: an index per schema version builds up on
// its owner's disk for good, a skein's index is removed while that skein
// writes it, or two skeins hold one lock through two files of one name.
func TestAnIndexNothingWritesPastTheKeepIsRemoved(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	o := opts()
	o.KeepDays = 30
	x, err := Open(ctx, dir, o)
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	old, young := t0.AddDate(0, 0, -40), t0.AddDate(0, 0, -10)
	files := map[string]time.Time{
		Shared: old, "lock": old,
		"index-2.1.db": old, "index-2.1.db-wal": old, "index-2.1.db-shm": old, "index-2.1.lock": old,
		"index-2.2.db": old, "index-2.2.db-wal": t0, // an empty log a reader left now
		"index-2.3.db": young, "index-2.3.lock": young,
		"index-2.0.db": old, "index-2.0.lock": old, // its skein holds its lock
		"index-old-2026-08-01T000000.db": old,
	}
	for n, at := range files {
		body := []byte("x")
		if n == "index-2.2.db-wal" {
			body = nil
		}
		write(t, filepath.Join(dir, n), body, at)
	}
	if err := os.Chtimes(filepath.Join(dir, File), old, old); err != nil {
		t.Fatal(err)
	}
	held, err := lock.Take(filepath.Join(dir, "index-2.0.lock"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Release() }()
	due := map[string]bool{}
	for _, o := range Others(ctx, dir, 30, t0) {
		due[o.Name] = o.Due
	}
	if want := map[string]bool{Shared: true, "index-2.0.db": true, "index-2.1.db": true, "index-2.2.db": true, "index-2.3.db": false}; !maps.Equal(due, want) {
		t.Errorf("due: %v, want %v", due, want)
	}

	if _, err := x.Round(ctx, Budget{}, func(Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	var left []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		left = append(left, e.Name())
	}
	for _, n := range []string{File, Lock, "lock", "index-2.1.lock", "index-2.3.db", "index-2.3.lock", "index-2.0.db", "index-2.0.lock", "index-old-2026-08-01T000000.db"} {
		if !slices.Contains(left, n) {
			t.Errorf("%s was removed: %v", n, left)
		}
	}
	for _, n := range []string{Shared, "index-2.1.db", "index-2.1.db-wal", "index-2.1.db-shm", "index-2.2.db", "index-2.2.db-wal"} {
		if slices.Contains(left, n) {
			t.Errorf("%s was kept: %v", n, left)
		}
	}
}

// write makes path holding b, last written at.
func write(t *testing.T, path string, b []byte, at time.Time) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}
