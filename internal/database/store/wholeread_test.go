//go:build cgo

package store

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// wholeLedger is a fleet's database whose ledger holds 18,000 lines and
// about 45 MB of payloads, and what reads every one of its blocks.
func wholeLedger(t *testing.T) (w *Writer, fill func() (blocks int64)) {
	t.Helper()
	ctx := t.Context()
	w, err := OpenFleetWriterOn(ctx, paths.Dirs{State: isolate.TempDir(t)}, "acme", spec.DatabaseShare{Threads: 1, Memory: 256 << 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	for _, q := range []string{
		`CREATE TEMP TABLE kept AS SELECT i, encode('{"reason":"' || string_agg(sha256(i || '-' || k), '') || '"}') AS bytes FROM range(1, 18001) t(i), range(64) u(k) GROUP BY i`,
		`INSERT INTO content (digest, bytes) SELECT sha256(bytes), bytes FROM kept`,
		`INSERT INTO ledger (machine, seq, "at", action, class, payload_digest, prev_hash, hash)` +
			` SELECT 'box', i, now(), 'started', 'full', unhex(sha256(bytes)), unhex(sha256('prev')), unhex(sha256(i::VARCHAR)) FROM kept`,
		`DROP TABLE kept`,
		`CHECKPOINT`,
	} {
		if _, err := w.s.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	return w, func() int64 {
		t.Helper()
		var n int64
		if err := w.s.db.QueryRowContext(ctx, `SELECT count(DISTINCT md5(bytes)) FROM content`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		n = blocksOf(ctx, t, w)
		if n <= blocksKept {
			t.Fatalf("a read of every payload holds %d bytes of blocks, want over %d for the test to say anything", n, blocksKept)
		}
		return n
	}
}

// blocksOf is the memory w's database holds blocks of its file in.
func blocksOf(ctx context.Context, t *testing.T, w *Writer) (n int64) {
	t.Helper()
	if err := w.s.db.QueryRowContext(ctx, `SELECT memory_usage_bytes FROM duckdb_memory() WHERE tag = 'BASE_TABLE'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A read of a fleet's whole database gives back the blocks it read as it
// ends, the last of them where several run; one that ends while a statement
// still runs leaves them to the next read of the ledger.
//
// What it costs when this fails: a fleet's first round reads its whole
// ledger, and the blocks stay in memory for as long as the fleet runs, 348 MB
// of a 640 MB file.
func TestAWholeReadGivesItsBlocksBack(t *testing.T) {
	t.Parallel()
	w, fill := wholeLedger(t)
	backups := isolate.TempDir(t)
	for name, read := range map[string]func(context.Context) error{
		"the ledger from its start": func(ctx context.Context) error { return w.LedgerAfter(ctx, "box", 0, io.Discard) },
		"a backup": func(ctx context.Context) error {
			return w.Backup(ctx, filepath.Join(backups, strconv.FormatInt(time.Now().UnixNano(), 10)))
		},
		"a sweep": func(ctx context.Context) error { _, err := w.Sweep(ctx, time.Now().AddDate(-1, 0, 0)); return err },
	} {
		end := w.s.hot.whole()
		fill()
		if err := read(t.Context()); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if n := blocksOf(t.Context(), t, w); n <= blocksKept {
			t.Errorf("%s gave blocks back, %d bytes left, while another whole read ran", name, n)
		}
		end()
		rows, err := w.s.db.QueryContext(t.Context(), `SELECT seq FROM ledger`)
		if err != nil {
			t.Fatal(err)
		}
		if err := read(t.Context()); err != nil {
			t.Fatalf("%s beside a read: %v", name, err)
		}
		if n := blocksOf(t.Context(), t, w); n <= blocksKept {
			t.Errorf("%s gave blocks back, %d bytes left, under a read that still ran", name, n)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			t.Fatal(err)
		}
		// a round's usual ask, past the newest line
		if err := w.LedgerAfter(t.Context(), "box", 18000, io.Discard); err != nil {
			t.Fatal(err)
		}
		if n := blocksOf(t.Context(), t, w); n > blocksKept {
			t.Errorf("%s left %d bytes of blocks past the next read of the ledger, want %d at most", name, n, blocksKept)
		}
	}
}

// A swap waits for a read from before an earlier swap that gave up, and the
// database answers after both.
//
// What it costs when this fails: a compaction after a give-back that met a
// read closes the file under that read, the close hangs, and every statement
// after it fails.
func TestASwapWaitsForAReadFromBeforeOneThatGaveUp(t *testing.T) {
	t.Parallel()
	s, err := Open(t.Context(), filepath.Join(isolate.TempDir(t), "record.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	s.hot.closeWithin = 200 * time.Millisecond
	rows, err := s.db.QueryContext(t.Context(), `SELECT i FROM range(100000) t(i)`)
	if err != nil {
		t.Fatal(err)
	}
	nothing := func() error { return nil }
	for _, try := range []string{"the first swap", "the second"} {
		if swapped, err := s.hot.swap(s.db, time.Now().Add(5*time.Millisecond), nothing); swapped || err == nil || errors.Is(err, spec.ErrNotClosed) {
			t.Errorf("%s under a read: swapped %v, %v, want it to give up", try, swapped, err)
		}
		if _, err := s.db.ExecContext(t.Context(), `SELECT 1`); err != nil {
			t.Errorf("a statement after %s: %v", try, err)
		}
	}
	n := 0
	for rows.Next() {
		n++
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil || n != 100000 {
		t.Errorf("the read gave %d rows, %v, want 100000", n, err)
	}
	if swapped, err := s.hot.swap(s.db, time.Now(), nothing); !swapped || err != nil {
		t.Errorf("a swap once the read ended: swapped %v, %v", swapped, err)
	}
}

// A database in memory keeps what it holds after a whole read.
//
// What it costs when this fails: closing it to give blocks back loses it.
func TestADatabaseInMemoryIsNeverClosedToGiveBlocksBack(t *testing.T) {
	t.Parallel()
	w, err := OpenWriter(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	if _, err := w.s.db.ExecContext(t.Context(), `CREATE TABLE kept AS SELECT string_agg(sha256(i || '-' || k), '') AS v FROM range(18000) t(i), range(64) u(k) GROUP BY i`); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Sweep(t.Context(), time.Now().AddDate(-1, 0, 0)); err != nil {
		t.Fatal(err)
	}
	if swapped, err := w.s.hot.swap(w.s.db, time.Now(), func() error { return nil }); swapped || err == nil {
		t.Errorf("a swap of a database in memory: swapped %v, %v, want it refused", swapped, err)
	}
	var n int64
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM kept`).Scan(&n); err != nil || n != 18000 {
		t.Errorf("%d rows after a sweep, %v, want 18000", n, err)
	}
}

// Statements that run beside give-backs made again and again are all
// answered, a write, a write rolled back, a read of the ledger and a read of
// every payload, and every write is there after them. It ends by what was
// done and not by a clock.
//
// A give-back needs a moment with no statement running, and on a slow
// machine the read of every payload leaves none. So where a run of tries gave
// nothing back, the test makes the moment: it holds new statements until the
// give-back has begun to close the file, and lets them in then. Statements
// that came while the file was closed are counted too: without one the test
// says nothing, and a give-back that closes no file has none.
//
// What it costs when this fails: a hook's write or a screen's read is
// refused, or a rollback refused its memory has DuckDB end the whole
// database, and the fleet stops until skein-database starts again.
func TestNothingIsRefusedWhileBlocksAreGivenBack(t *testing.T) {
	t.Parallel()
	w, fill := wholeLedger(t)
	fill()
	const wanted, reads, undos, meets = 3, 10, 60, 3
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	over := make(chan struct{})
	end := sync.OnceFunc(func() { close(over) })
	var wg sync.WaitGroup
	var wrote, read, undone, met atomic.Int64
	var gate sync.RWMutex // read while a statement runs, held to let none begin
	closing := func() bool {
		w.s.hot.mu.Lock()
		defer w.s.hot.mu.Unlock()
		return w.s.hot.swapping != nil
	}
	enough := func() bool {
		return w.s.hot.letGone.Load() >= wanted && read.Load() >= reads && undone.Load() >= undos && met.Load() >= meets
	}
	again := func(what string, every time.Duration, do func(ctx context.Context, i int) error) {
		wg.Go(func() {
			tick := time.NewTicker(every)
			defer tick.Stop()
			for i := 0; ; i++ {
				select {
				case <-over:
					return
				case <-ctx.Done():
					return
				case <-tick.C:
				}
				if err := do(ctx, i); err != nil {
					if ctx.Err() == nil { // one the minute's end cut off was not refused
						t.Errorf("%s, try %d: %v", what, i, err)
					}
					end()
					return
				}
				if enough() {
					end()
				}
			}
		})
	}
	if _, err := w.s.db.ExecContext(ctx, `CREATE TABLE beside (i INTEGER)`); err != nil {
		t.Fatal(err)
	}
	beside := func(what string, every time.Duration, do func(ctx context.Context, i int) error) {
		again(what, every, func(ctx context.Context, i int) error {
			gate.RLock()
			defer gate.RUnlock()
			if closing() {
				met.Add(1)
			}
			return do(ctx, i)
		})
	}
	beside("a write", 3*time.Millisecond, func(ctx context.Context, i int) error {
		_, err := w.s.db.ExecContext(ctx, `INSERT INTO beside VALUES (?)`, i)
		if err == nil {
			wrote.Add(1)
		}
		return err
	})
	beside("a write rolled back", 20*time.Millisecond, func(ctx context.Context, i int) error {
		tx, err := w.s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `CREATE TEMP TABLE undone AS SELECT bytes FROM content LIMIT 500`)
		err = errors.Join(err, tx.Rollback())
		undone.Add(1)
		return err
	})
	beside("a read of the ledger", 50*time.Millisecond, func(ctx context.Context, _ int) error {
		return w.LedgerAfter(ctx, "box", 17900, io.Discard)
	})
	beside("a read of every payload", 150*time.Millisecond, func(ctx context.Context, _ int) error {
		var n int64
		defer read.Add(1)
		defer w.s.hot.filled.Store(true)
		return w.s.db.QueryRowContext(ctx, `SELECT count(DISTINCT md5(bytes)) FROM content`).Scan(&n)
	})
	const free = 20 // tries beside the statements before one is given its moment
	var made int64
	tries, given := 0, 0
	again("a give-back", time.Millisecond, func(ctx context.Context, _ int) error {
		if n := w.s.hot.letGone.Load(); n != made {
			made, tries = n, 0
		}
		tries++
		w.s.hot.filled.Store(true)
		if tries <= free {
			return w.letGo(ctx)
		}
		tries = 0
		given++
		gate.Lock() // what runs ends, and nothing new begins
		done := make(chan error, 1)
		go func() { done <- w.letGo(ctx) }()
		for {
			select {
			case err := <-done:
				gate.Unlock()
				return err
			case <-time.After(50 * time.Microsecond):
			}
			if closing() {
				gate.Unlock()
				return <-done
			}
		}
	})
	wg.Wait()
	if !enough() {
		t.Errorf("%d give-backs, %d reads, %d rollbacks and %d statements that met a closed file before the test ended, want %d, %d, %d and %d at least for it to say anything",
			w.s.hot.letGone.Load(), read.Load(), undone.Load(), met.Load(), wanted, reads, undos, meets)
	}
	var n int64
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM beside`).Scan(&n); err != nil || n != wrote.Load() {
		t.Errorf("%d writes are there, %v, want %d", n, err, wrote.Load())
	}
	t.Logf("%d writes, %d give-backs, %d moments made for one, %d statements met a closed file", n, w.s.hot.letGone.Load(), given, met.Load())
}
