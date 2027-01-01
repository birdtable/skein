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

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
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

// A copy is built in the first of its shares it fits: one whose key runs out
// of the first is begun again in the next, whole, and one that fits the
// first stays in it, however much the next would give.
//
// What it costs when this fails: a backup of every fleet takes a gigabyte
// more of the Mac its agents run on, or a machine of millions of events is
// never backed up again.
func TestACopyIsBuiltInTheFirstShareItFits(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, path := keyedDB(t)
	c, err := w.s.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := c.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := path + ".out"
	if err := errors.Join(exportDatabase(ctx, tx, dir), tx.Rollback(), c.Close()); err != nil {
		t.Fatal(err)
	}
	tight, roomy := testShare(keyedBound), testShare("512MiB")
	if db, err := importDatabase(ctx, path+".tight", dir, []spec.DatabaseShare{tight}); !errors.Is(err, spec.ErrDatabaseAtBound) {
		t.Fatalf("the copy in %s alone came to %v, %v, want it refused for want of memory", keyedBound, db, err)
	}
	for _, c := range []struct {
		name   string
		shares []spec.DatabaseShare
		want   string
	}{
		{"past the first", []spec.DatabaseShare{tight, roomy}, readBack(t, "512MiB")},
		{"within the first", []spec.DatabaseShare{roomy, testShare("1GiB")}, readBack(t, "512MiB")},
	} {
		db, err := importDatabase(ctx, path+".copy", dir, c.shares)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var rows int
		var bound string
		err = db.QueryRowContext(ctx, `SELECT count(*), current_setting('memory_limit') FROM events`).Scan(&rows, &bound)
		if err := errors.Join(err, db.Close(), removeCopy(path+".copy")); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if rows != 600_000 || bound != c.want {
			t.Errorf("%s: the copy holds %d events under %s, want 600000 under %s", c.name, rows, bound, c.want)
		}
	}
	if s := copyShares(); s[0].Memory > 256<<20 || s[len(s)-1].Memory < 1<<30 {
		t.Errorf("a copy is tried in %+v, want 256 MiB at most first and 1 GiB at last", s)
	}
}

// A copy of wide rows, and an export of them, is written out in what a
// fleet's database is given by default, while the writes beside it go on:
// 44,000 rows of 2 KiB, 14,000 of them deleted. The rows keep their order,
// shown on 400,000 narrow ones, which the two threads machine.toml may give
// it write out side by side.
//
// What it costs when this fails: a fleet whose events carry a lot is never
// backed up nor made smaller, and a write beside the copy is lost for want
// of memory; or a session's calls read back in another order than they ran.
func TestACopyOfWideRowsFitsTheDefaultBoundAndKeepsTheirOrder(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	share := spec.DatabaseShare{Threads: 2, Memory: spec.DefaultFleetDatabaseMemory}
	w, err := OpenFleetWriterOn(ctx, paths.Dirs{State: isolate.TempDir(t)}, "acme", share)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	writeSQL(t, w, `CREATE SEQUENCE kept_id`)
	writeSQL(t, w, `CREATE TABLE calls (id BIGINT DEFAULT nextval('kept_id'), ts TIMESTAMP, kind VARCHAR, data VARCHAR)`)
	const made, batch, deleted = 44_000, 4_000, 14_000
	for from := 0; from < made; from += batch {
		writeSQL(t, w, `INSERT INTO calls (ts, kind, data) SELECT TIMESTAMP '2026-12-01' + to_microseconds(i * 1000), 'edge',
			array_to_string([md5(i::VARCHAR || '-' || j::VARCHAR) FOR j IN range(64)], '') FROM range($1::BIGINT, $2::BIGINT) t(i)`, from, from+batch)
	}
	writeSQL(t, w, `DELETE FROM calls WHERE id <= $1`, deleted)
	writeSQL(t, w, `CREATE TABLE steps_run AS SELECT i AS id, md5(i::VARCHAR) || md5((i + 1)::VARCHAR) AS data FROM range(400000) t(i)`)
	if _, err := w.s.db.ExecContext(ctx, `CHECKPOINT`); err != nil {
		t.Fatal(err)
	}
	beside := writeOn(t, w)
	if err := w.Backup(ctx, filepath.Join(isolate.TempDir(t), "acme.bak")); err != nil {
		t.Errorf("back up wide rows: %v", err)
	}
	if _, _, err := w.Export(ctx, "all"); err != nil {
		t.Errorf("export wide rows: %v", err)
	}
	rule := compactRule()
	rule.MinFree = 0.1
	if out, err := w.Compact(ctx, rule); err != nil || out.Skipped != "" {
		t.Errorf("compact wide rows: %+v, %v", out, err)
	}
	beside.end(t)
	var wide, back int64
	if err := w.s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM calls WHERE kind = 'edge'), count(*) FILTER (WHERE id < before)
		FROM (SELECT id, lag(id) OVER (ORDER BY rowid) AS before FROM steps_run)`).Scan(&wide, &back); err != nil {
		t.Fatal(err)
	}
	if wide != made-deleted {
		t.Errorf("the compacted database holds %d wide rows, want %d", wide, made-deleted)
	}
	if back != 0 {
		t.Errorf("the compacted database's rows go back %d times, want them in the order they were written", back)
	}
}

// One copy is made at a time: while one database is compacted another's
// backup waits, as a compaction does while a backup is made, and either
// gives up with its caller, having written nothing.
//
// What it costs when this fails: a machine of ten fleets makes ten copies at
// once, each with up to 1 GiB, and its agents are stopped for want of memory.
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
