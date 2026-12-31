//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// compactRule is the rule the tests compact under: a quarter free, and a
// hold long enough for a loaded machine, as the Engine's is not.
// compactRule's hold is a bound no case here is about, so a slow runner does
// not refuse a swap that was only late: the hold's refusal is the row of
// TestACompactionThatFailsLeavesTheFileAsItWas with a hold of a nanosecond, and
// that the writer is not held through the copy is TestTheSweepShrinksTheFile's
// writes during it.
func compactRule() spec.CompactRule {
	return spec.CompactRule{MinFree: 0.25, MaxReplay: 100_000, Hold: time.Minute}
}

// sweptDB is a writer over a made-up database of 400,000 old rows, 80% of
// them deleted as a sweep deletes them, and checkpointed: its file is as
// big as before and mostly free blocks.
func sweptDB(t *testing.T) (*Writer, string) {
	t.Helper()
	ctx := t.Context()
	path := filepath.Join(isolate.TempDir(t), "record.duckdb")
	w, err := OpenWriter(ctx, path)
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
	writeSQL(t, w, `INSERT INTO calls (ts, kind, data) SELECT TIMESTAMP '2026-12-01' + to_microseconds(i * 1000), 'edge-' || (i % 7),
		md5(i::VARCHAR) || md5((i * 3)::VARCHAR) FROM range(400000) t(i)`)
	writeSQL(t, w, `DELETE FROM calls WHERE ts < TIMESTAMP '2026-12-01' + INTERVAL 320 SECOND`)
	if _, err := w.s.db.ExecContext(ctx, `CHECKPOINT`); err != nil {
		t.Fatal(err)
	}
	return w, path
}

// writeSQL runs q as one of the writer's writes.
func writeSQL(t *testing.T, w *Writer, q string, args ...any) {
	t.Helper()
	if err := w.queue(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, q, args...)
		return err
	}); err != nil {
		t.Fatal(q, err)
	}
}

// rowsIn is the rows of table in the database the writer holds.
func rowsIn(t *testing.T, w *Writer, table string) int64 {
	t.Helper()
	var n int64
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM `+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// writing is a writer's writes made while a compaction runs: facts (their
// seq the store's sequence's), calls (kept_id's) and a RETURNING write each
// round, until stop. Each write that answered nil is counted.
type writesOn struct {
	puts, calls atomic.Int64
	errs        []error
	mu          sync.Mutex
	stop        chan struct{}
	done        sync.WaitGroup
}

func writeOn(t *testing.T, w *Writer) *writesOn {
	t.Helper()
	wr := &writesOn{stop: make(chan struct{})}
	wr.done.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-wr.stop:
				return
			default:
			}
			err := w.Put(context.Background(), []spec.Fact{{Entity: "agent:builder-" + strconv.Itoa(i), Field: "state", Value: "busy",
				Source: "test", At: time.Unix(int64(i), 0)}}, "test", strconv.Itoa(i))
			if err == nil {
				wr.puts.Add(1)
			}
			if err == nil {
				err = w.queue(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
					var id int64
					return tx.QueryRowContext(ctx, `INSERT INTO calls (ts, kind, data) VALUES ($1, 'kept', 'x') RETURNING id`,
						time.Date(2026, 12, 10, 0, 0, i, 0, time.UTC)).Scan(&id)
				})
				if err == nil {
					wr.calls.Add(1)
				}
			}
			if err != nil {
				wr.mu.Lock()
				wr.errs = append(wr.errs, err)
				wr.mu.Unlock()
				return
			}
		}
	})
	return wr
}

func (wr *writesOn) end(t *testing.T) {
	t.Helper()
	close(wr.stop)
	wr.done.Wait()
	for _, err := range wr.errs {
		t.Errorf("a write while the file was compacted: %v", err)
	}
}

// reading reads the database while a compaction runs, and keeps its errors.
// A read that waits past readHang fails on its context, a hang's verdict and
// no speed bar.
type readsOn struct {
	errs atomic.Int64
	last atomic.Value
	stop chan struct{}
	done sync.WaitGroup
}

// readHang is how long a read may wait on a compaction before it counts as hung.
const readHang = 10 * time.Second

func readOn(w *Writer) *readsOn {
	r := &readsOn{stop: make(chan struct{})}
	r.done.Go(func() {
		for {
			select {
			case <-r.stop:
				return
			default:
			}
			var n int64
			ctx, cancel := context.WithTimeout(context.Background(), readHang)
			if err := w.s.db.QueryRowContext(ctx, `SELECT count(*) FROM calls`).Scan(&n); err != nil {
				r.errs.Add(1)
				r.last.Store(err.Error())
			}
			cancel()
		}
	})
	return r
}

func (r *readsOn) end(t *testing.T) {
	t.Helper()
	close(r.stop)
	r.done.Wait()
	if n := r.errs.Load(); n > 0 {
		t.Errorf("%d reads failed while the file was compacted, the last: %v", n, r.last.Load())
	}
}

func TestTheSweepShrinksTheFile(t *testing.T) {
	t.Parallel()
	w, path := sweptDB(t)
	wr := writeOn(t, w)
	r := readOn(w)
	var during int64
	w.copied = func() {
		// the copy is made: the writer goes on while it waits for the replay
		// a writer held through the copy makes none, and the case ends here
		// at a deadline that is no speed bar: a hang's verdict
		end := time.Now().Add(readHang)
		for at := wr.calls.Load(); wr.calls.Load() < at+20; {
			if time.Now().After(end) {
				t.Errorf("the writer made no 20 writes in %s while the copy waited: held through the copy", readHang)
				return
			}
			runtime.Gosched()
		}
		during = wr.calls.Load()
		if j := jobNamed(w, "compaction"); j.BusySince == nil || j.BusyWith != "copy the file" {
			t.Errorf("while the copy waits, the writer's jobs say %+v", j)
		}
	}
	got, err := w.Compact(t.Context(), compactRule())
	if err != nil {
		t.Fatal(err)
	}
	for at := wr.calls.Load(); wr.calls.Load() < at+5; { // writes go on after the swap
		runtime.Gosched()
	}
	wr.end(t)
	r.end(t)
	if got.Skipped != "" {
		t.Fatalf("skipped: %s", got.Skipped)
	}
	if j := jobNamed(w, "compaction"); j.BusySince != nil || j.LastAt == nil || j.LastUnit == nil || j.Failed != "" {
		t.Errorf("once it ended, the writer's jobs say %+v", j)
	}
	usedBefore := (got.Blocks - got.Free) * got.Before / got.Blocks
	t.Logf("file %d bytes before, %d after (%d of %d blocks free); %d statements run again; %s",
		got.Before, got.After, got.Free, got.Blocks, got.Replayed, got.Took)
	if got.After >= got.Before/2 {
		t.Errorf("the file is %d bytes after compaction, from %d: not smaller by what the delete freed", got.After, got.Before)
	}
	if got.After > usedBefore*3/2 {
		t.Errorf("the file is %d bytes after compaction, over half again the %d its used blocks took", got.After, usedBefore)
	}
	if got.Replayed == 0 || during == 0 {
		t.Errorf("no write was run again (%d statements, %d writes made during the copy)", got.Replayed, during)
	}
	if _, err := os.Stat(path + compactSuffix); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the copy's file is still there: %v", err)
	}
	// every write that answered nil is in the file now in place, and in
	// it again once it is opened afresh
	want := func(w *Writer) {
		t.Helper()
		if n := rowsIn(t, w, "facts"); n != wr.puts.Load() {
			t.Errorf("facts holds %d rows, %d were put", n, wr.puts.Load())
		}
		if n := rowsIn(t, w, "calls WHERE kind = 'kept'"); n != wr.calls.Load() {
			t.Errorf("calls holds %d written rows, %d were written", n, wr.calls.Load())
		}
		if n := rowsIn(t, w, "(SELECT id FROM calls GROUP BY id HAVING count(*) > 1)"); n != 0 {
			t.Errorf("%d ids of calls are given twice: the sequence went back", n)
		}
	}
	want(w)
	writeSQL(t, w, `INSERT INTO calls (ts, kind, data) VALUES (now(), 'after', 'x')`)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := OpenWriter(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = again.Close() })
	want(again)
	if n := rowsIn(t, again, "calls WHERE kind = 'after'"); n != 1 {
		t.Errorf("a write after the swap is not in the file: %d rows", n)
	}
}

func TestACompactionThatFailsLeavesTheFileAsItWas(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		rule spec.CompactRule
		why  string
	}{
		{"more writes than its replay takes", spec.CompactRule{MinFree: 0.25, MaxReplay: 1, Hold: 2 * time.Second}, "more than 1 statements"},
		{"a hold too short for its replay", spec.CompactRule{MinFree: 0.25, MaxReplay: 100_000, Hold: time.Nanosecond}, "past its hold"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w, path := sweptDB(t)
			before := rowsIn(t, w, "calls")
			w.copied = func() {
				for i := range 5 {
					writeSQL(t, w, `INSERT INTO calls (ts, kind, data) VALUES ($1, 'during', 'x')`, time.Unix(int64(i), 0))
				}
			}
			got, err := w.Compact(t.Context(), tc.rule)
			if err == nil || !strings.Contains(err.Error(), tc.why) {
				t.Fatalf("err = %v, want one saying %q", err, tc.why)
			}
			if tc.why == "past its hold" && !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("err = %v, want the replay cut short at the hold, not timed after it", err)
			}
			if got.After != 0 {
				t.Errorf("a failed compaction says the file is %d bytes after it", got.After)
			}
			if j := jobNamed(w, "compaction"); !strings.Contains(j.Failed, tc.why) {
				t.Errorf("the writer's jobs say %+v, want its failure", j)
			}
			if _, err := os.Stat(path + compactSuffix); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("the copy's file is still there: %v", err)
			}
			if n := rowsIn(t, w, "calls"); n != before+5 {
				t.Errorf("calls holds %d rows, want %d", n, before+5)
			}
			size, err := FileSize(path)
			if err != nil {
				t.Fatal(err)
			}
			if size < got.Before {
				t.Errorf("the file shrank to %d from %d, though its compaction failed", size, got.Before)
			}
			writeSQL(t, w, `INSERT INTO calls (ts, kind, data) VALUES (now(), 'after', 'x')`)
		})
	}
}

func TestAFileWithFewFreeBlocksIsNotCompacted(t *testing.T) {
	t.Parallel()
	path := filepath.Join(isolate.TempDir(t), "record.duckdb")
	w, err := OpenWriter(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	writeSQL(t, w, `CREATE TABLE calls AS SELECT i, md5(i::VARCHAR) AS data FROM range(100000) t(i)`)
	if _, err := w.s.db.ExecContext(t.Context(), `CHECKPOINT`); err != nil {
		t.Fatal(err)
	}
	got, err := w.Compact(t.Context(), compactRule())
	if err != nil {
		t.Fatal(err)
	}
	if got.Skipped == "" || got.After != 0 {
		t.Fatalf("compacted a file with %d of %d blocks free: %+v", got.Free, got.Blocks, got)
	}
	t.Log(got.Skipped)
}

func TestADiskWithoutRoomOrUnreadIsNotCompacted(t *testing.T) {
	t.Parallel()
	w, path := sweptDB(t)
	little := int64(1 << 20)
	for _, disk := range []spec.DiskReading{{Path: "/", Free: &little}, {Path: "/", Unread: "statfs: no such volume"}} {
		rule := compactRule()
		rule.Disk = func() spec.DiskReading { return disk }
		got, err := w.Compact(t.Context(), rule)
		if err != nil {
			t.Fatal(err)
		}
		if got.Skipped == "" || got.After != 0 {
			t.Fatalf("compacted with the disk reading %+v: %+v", disk, got)
		}
		t.Log(got.Skipped)
		if _, err := os.Stat(path + compactSuffix); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a copy's file is there: %v", err)
		}
	}
}

// A compaction holds the writer only when no request waits: a request queued
// after the compaction's swap, both behind a write that holds the writer, is
// committed before the copy takes the file's place. The test judges the
// order, and no time.
//
// What it costs when this fails: a tool call that already waits for the
// writer waits for the whole swap as well, up to the rule's hold.
func TestACompactionWaitsForTheRequestsThatWait(t *testing.T) {
	t.Parallel()
	w, path := sweptDB(t)
	running, release, errs := make(chan struct{}), make(chan struct{}), make(chan error, 2)
	var swapped error // what the request found where the copy's file stands until the swap
	w.copied = func() {
		go func() {
			errs <- w.queue(context.Background(), func(context.Context, *sql.Tx) error {
				close(running)
				<-release
				return nil
			})
		}()
		<-running
		go func() {
			defer close(release)
			end := time.Now().Add(readHang)
			until := func(what string, is func() bool) bool {
				for !is() {
					if time.Now().After(end) {
						t.Errorf("%s was not queued in %s", what, readHang)
						return false
					}
					runtime.Gosched()
				}
				return true
			}
			// the swap, in whichever queue it waits
			if !until("the swap", func() bool { return len(w.in)+*w.below.state(time.Now()).Waiting > 0 }) {
				errs <- nil
				return
			}
			before := len(w.in)
			go func() {
				errs <- w.queue(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
					_, swapped = os.Stat(path + compactSuffix)
					_, err := tx.ExecContext(ctx, `INSERT INTO calls (ts, kind, data) VALUES (now(), 'request', 'x')`)
					return err
				})
			}()
			until("the request", func() bool { return len(w.in) > before })
		}()
	}
	got, err := w.Compact(t.Context(), compactRule())
	if err != nil || got.Skipped != "" {
		t.Fatalf("the compaction did not run: %v %s", err, got.Skipped)
	}
	for range cap(errs) {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if swapped != nil {
		t.Errorf("the copy took the file's place before a request that waited: %v", swapped)
	}
	if n := rowsIn(t, w, "calls WHERE kind = 'request'"); n != 1 {
		t.Errorf("the compacted file holds %d of the request's rows, want 1", n)
	}
}

func TestCloseStopsACompaction(t *testing.T) {
	t.Parallel()
	w, path := sweptDB(t)
	closed := make(chan error, 1)
	w.copied = func() {
		go func() { closed <- w.Close() }()
		for w.compacting.Load() != nil && !w.isClosed() {
			runtime.Gosched()
		}
	}
	_, err := w.Compact(t.Context(), compactRule())
	if err == nil {
		t.Fatal("a compaction went on through its writer's close")
	}
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + compactSuffix); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the copy's file is still there: %v", err)
	}
	again, err := OpenWriter(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close() }()
	if n := rowsIn(t, again, "calls"); n != 80000 {
		t.Errorf("calls holds %d rows after the close, want 80000", n)
	}
}

// jobNamed is w's job named name, the zero JobState where it has none.
func jobNamed(w *Writer, name string) spec.JobState {
	for _, j := range w.Jobs() {
		if j.Name == name {
			return j
		}
	}
	return spec.JobState{}
}

// isClosed is whether w's Close has begun.
func (w *Writer) isClosed() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.closed
}

// A sequence that has given no value at the snapshot, and gives some while
// the copy is written out, gives the copy's replay the same values it gave
// the database: EXPORT writes it as it is then, ahead of the snapshot.
func TestASequenceUnusedAtTheSnapshotStartsTheCopyWhereItWas(t *testing.T) {
	t.Parallel()
	w, _ := sweptDB(t)
	put := func(i int) {
		t.Helper()
		if err := w.Put(t.Context(), []spec.Fact{{Entity: "agent:builder-" + strconv.Itoa(i), Field: "state", Value: "busy",
			Source: "test", At: time.Unix(int64(i), 0)}}, "test", strconv.Itoa(i)); err != nil {
			t.Fatal(err)
		}
	}
	w.begun = func() {
		for i := range 3 { // seq gives 1 to 3 after the snapshot, before the export reads it
			put(i)
		}
	}
	w.copied = func() { put(3) }
	got, err := w.Compact(t.Context(), compactRule())
	if err != nil {
		t.Fatal(err)
	}
	if got.Skipped != "" || got.Replayed != 8 {
		t.Fatalf("skipped %q, %d statements run again, want 8", got.Skipped, got.Replayed)
	}
	var seqs string
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT string_agg(seq::VARCHAR, ',' ORDER BY seq) FROM facts`).Scan(&seqs); err != nil {
		t.Fatal(err)
	}
	if seqs != "1,2,3,4" {
		t.Errorf("the compacted file's facts have seq %s, want 1,2,3,4 as the database gave them", seqs)
	}
}
