//go:build cgo

package store

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// keyedBound is the bound the keyed database is opened under: its primary
// key's index is several times it, as the machine's 3.2 million events
// were several times its 128 MiB.
const keyedBound = "32MiB"

// keyedDB is a writer, bound by keyedBound, over a database of 600,000
// events keyed by a text id, 400,000 more deleted as a sweep deletes them
// and checkpointed. The rows were written under a wider bound, as a live
// database takes them in one batch at a time.
func keyedDB(t *testing.T) (*Writer, string) {
	t.Helper()
	ctx := t.Context()
	path := filepath.Join(isolate.TempDir(t), "machine.duckdb")
	made, _, err := connectHot(ctx, path, testShare("1GiB"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE events (id VARCHAR PRIMARY KEY, ts TIMESTAMP NOT NULL, data VARCHAR)`,
		`INSERT INTO events SELECT md5(i::VARCHAR) || '-' || i, TIMESTAMP '2026-12-01' + to_microseconds(i * 1000), md5((i * 3)::VARCHAR) FROM range(1000000) t(i)`,
		`DELETE FROM events WHERE ts < TIMESTAMP '2026-12-01' + INTERVAL 400 SECOND`,
		`CHECKPOINT`,
	} {
		if _, err := made.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	if err := closeOnce(made); err != nil {
		t.Fatal(err)
	}
	db, hot, err := connectHot(ctx, path, testShare(keyedBound))
	if err != nil {
		t.Fatal(err)
	}
	w, err := start(ctx, &Store{db: db, hot: hot})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	return w, path
}

// boundOf is the memory_limit db's connections read.
func boundOf(t *testing.T, w *Writer) string {
	t.Helper()
	var memory string
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT current_setting('memory_limit')`).Scan(&memory); err != nil {
		t.Fatal(err)
	}
	return memory
}

// A copy builds its keys in memory of its own: the machine's database, its
// events' key several times its bound, ran out of memory at every
// compaction and never shrank. The database's own bound holds
// before the copy and after it.
func TestACompactionOfAKeyPastTheBoundCompletes(t *testing.T) {
	t.Parallel()
	w, path := keyedDB(t)
	want := readBack(t, keyedBound)
	if got := boundOf(t, w); got != want {
		t.Fatalf("the database's bound reads %s before the compaction, want %s", got, want)
	}
	out, err := w.Compact(t.Context(), compactRule())
	if err != nil {
		t.Fatalf("compact a database whose key is past its bound: %v", err)
	}
	if out.Skipped != "" || out.After >= out.Before {
		t.Fatalf("the file went from %d to %d bytes (skipped: %q), want it smaller", out.Before, out.After, out.Skipped)
	}
	if n := rowsIn(t, w, "events"); n != 600_000 {
		t.Errorf("the compacted database holds %d events, want 600000", n)
	}
	if got := boundOf(t, w); got != want {
		t.Errorf("the database's bound reads %s after the compaction, want %s: the copy's allowance is the copy's alone", got, want)
	}
	writeSQL(t, w, `INSERT INTO events VALUES ('after', TIMESTAMP '2026-12-02', 'x')`)
	if err := w.Backup(t.Context(), path+".bak"); err != nil {
		t.Fatalf("back up a database whose key is past its bound: %v", err)
	}
	if got := boundOf(t, w); got != want {
		t.Errorf("the database's bound reads %s after the backup, want %s", got, want)
	}
}

// One copy is made at a time: while one database is compacted another's
// backup waits, as a compaction does while a backup is made, and either
// gives up with its caller, having written nothing.
//
// What it costs when this fails: a machine of ten fleets makes ten copies at
// once, each with 1 GiB, and its agents are stopped for want of memory.
func TestOneCopyIsMadeAtATime(t *testing.T) {
	t.Parallel()
	compacted, path := sweptDB(t)
	other, _ := sweptDB(t)
	waits := func(what string, do func(context.Context) error) {
		t.Helper()
		ctx, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer stop()
		if err := do(ctx); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "wait for another") {
			t.Errorf("%s came to %v, want it to wait for the copy under way", what, err)
		}
	}
	dest := path + ".bak"
	asked := 0
	compacted.copied = func() {
		asked++
		waits("a backup during a compaction", func(ctx context.Context) error { return other.Backup(ctx, dest) })
	}
	if out, err := compacted.Compact(t.Context(), compactRule()); err != nil || out.Skipped != "" {
		t.Fatalf("the compaction came to %+v, %v", out, err)
	}
	if _, err := os.Stat(dest); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the backup that gave up left %s (%v)", dest, err)
	}
	compacted.reading = func(r io.Reader) io.Reader {
		asked++
		waits("a compaction during a backup", func(ctx context.Context) error {
			_, err := other.Compact(ctx, compactRule())
			return err
		})
		return r
	}
	if err := compacted.Backup(t.Context(), dest); err != nil {
		t.Fatal(err)
	}
	if asked != 2 {
		t.Errorf("%d copies were asked for beside another, want 2", asked)
	}
}
