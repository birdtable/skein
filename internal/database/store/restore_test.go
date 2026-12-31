//go:build cgo

package store

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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

// Three restores in one second each keep the database they replaced under a
// name of its own, the first of them the moment's, and a log left under the
// next name, with no database, is not written over.
//
// What it costs when this fails: a second restore in the same second is
// refused, or the record the first one replaced is lost.
func TestRestoresInOneSecondKeepEachReplacedDatabase(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	database, backup, at := filepath.Join(dir, "fleet.duckdb"), filepath.Join(dir, "backup.duckdb"), time.Unix(0, 0)
	w, err := OpenWriter(t.Context(), database)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Backup(t.Context(), backup); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	first := database + replaced + "19700101T000000Z"
	if err := os.WriteFile(first+"-2.wal", []byte("another's log"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{first, first + "-3", first + "-4"} {
		before, err := os.ReadFile(database)
		if err != nil {
			t.Fatal(err)
		}
		kept, err := Restore(t.Context(), backup, database, at)
		if err != nil || kept != want {
			t.Fatalf("a restore kept %q, %v; want %q", kept, err, want)
		}
		if got, err := os.ReadFile(kept); err != nil || !bytes.Equal(got, before) {
			t.Errorf("%s is not the database replaced: %v", kept, err)
		}
	}
	if log, err := os.ReadFile(first + "-2.wal"); err != nil || string(log) != "another's log" {
		t.Errorf("the log under a taken name is %q, %v", log, err)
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

// copied copies a file no process holds.
func copied(t *testing.T, from, to string) {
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
	whole, backup := filepath.Join(dir, "whole.duckdb"), filepath.Join(dir, "backup.duckdb")
	w, err := OpenWriter(t.Context(), filepath.Join(dir, "empty.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(w.Backup(t.Context(), backup), w.Close()); err != nil {
		t.Fatal(err)
	}
	// a hard stop leaves the writes in the database's log
	database := filepath.Join(stopped, "fleet.duckdb")
	killAt(t, "after-commit", database)
	copied(t, database, whole)
	copied(t, database+".wal", whole+".wal")
	want := shape(t, whole)
	if slices.Equal(want, shape(t, backup)) {
		t.Fatal("the stopped database holds no write the backup lacks, so this proves nothing")
	}

	if kept, err := restore(t.Context(), backup, database, time.Unix(0, 0), nil, failing); err == nil || kept != "" {
		t.Fatalf("a restore whose last step failed: kept %q, %v", kept, err)
	}
	if got := shape(t, database); !slices.Equal(got, want) {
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
	if _, err := restore(t.Context(), backup, database, time.Unix(0, 0), nil, failing); err == nil {
		t.Fatal("a restore whose last step failed said it did not")
	}
	if got, err := os.ReadFile(database + ".wal"); err != nil || string(got) != "its log" {
		t.Errorf("the log is %q, %v", got, err)
	}
	if got := names(t, stopped); !slices.Equal(got, []string{"fleet.duckdb", "fleet.duckdb.wal"}) {
		t.Errorf("the folder holds %v", got)
	}
}

// heldRead is a reader's end that takes its first line and then holds the read
// open until it is let go, as a slow client of the ledger does.
type heldRead struct {
	reading, let chan struct{}
	once         sync.Once
}

func (h *heldRead) Write(b []byte) (int, error) {
	h.once.Do(func() { close(h.reading); <-h.let })
	return len(b), nil
}

// The driver opens a path through DuckDB's cache of open databases, so a
// database a read still holds is the one the next open of its path gets. A
// restore closes the fleet's writer, moves the backup into its place and
// writes the gap on what it opens there: the restored database, only once
// the writer's close has waited out every read in flight.
//
// What it costs when this fails: the gap line goes into the replaced
// database, kept aside, and the restored ledger chains on with no word of
// what it lost.
func TestARestoreWritesOnTheRestoredDatabaseWhileAReadWasInFlight(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	database, backup := filepath.Join(dir, "fleet.duckdb"), filepath.Join(dir, "backup.duckdb")
	w, err := OpenWriter(t.Context(), database)
	if err != nil {
		t.Fatal(err)
	}
	record := func(w *Writer, action string) {
		t.Helper()
		if err := w.RecordLine(t.Context(), "acme", []byte(`{"project":"acme","machine":"box","action":"`+action+`","at":"2026-01-02T03:04:05Z"}`)); err != nil {
			t.Fatal(err)
		}
	}
	record(w, "started")
	if err := w.Backup(t.Context(), backup); err != nil {
		t.Fatal(err)
	}
	record(w, "watch")
	h := &heldRead{reading: make(chan struct{}), let: make(chan struct{})}
	read := make(chan error, 1)
	go func() { read <- w.LedgerLines(t.Context(), "", h) }()
	<-h.reading

	restored := make(chan error, 1)
	go func() {
		if err := w.Close(); err != nil {
			restored <- err
			return
		}
		if _, err := Restore(t.Context(), backup, database, time.Unix(0, 0)); err != nil {
			restored <- err
			return
		}
		g, err := OpenWriter(t.Context(), database)
		if err != nil {
			restored <- err
			return
		}
		err = g.RecordLine(t.Context(), "acme", []byte(`{"project":"acme","machine":"box","action":"gap","at":"2026-01-02T03:04:06Z"}`))
		restored <- errors.Join(err, g.Close())
	}()
	// A close that does not wait lets the restore end while the read is
	// held; one that waits holds it until the read is let go.
	var err2 error
	ended := false
	select {
	case err2 = <-restored:
		ended = true
	case <-time.After(time.Second):
	}
	close(h.let)
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	if !ended {
		err2 = <-restored
	}
	if err2 != nil {
		t.Fatal(err2)
	}

	s, err := Open(t.Context(), database)
	if err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	err = errors.Join(s.LedgerLines(t.Context(), "", &got), s.Close())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		action string
		n      int
	}{{"started", 1}, {"watch", 0}, {"gap", 1}} {
		if n := strings.Count(got.String(), `"action":"`+want.action+`"`); n != want.n {
			t.Errorf("the restored ledger holds %d %s lines, want %d:\n%s", n, want.action, want.n, got.String())
		}
	}
}
