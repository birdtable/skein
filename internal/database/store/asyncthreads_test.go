//go:build cgo

package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/duckdb/duckdb-go/v2"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// asyncStepLimit is how long one step of the test below may take before it
// is a hang: each takes seconds at most.
const asyncStepLimit = 2 * time.Minute

// errGivenUp rolls the interrupted write back.
var errGivenUp = errors.New("given up")

// ended is do's error, or that it did not end inside asyncStepLimit. A
// statement no thread runs never returns, so do is left behind then.
func ended(do func() error) error {
	done := make(chan error, 1)
	go func() { done <- do() }()
	select {
	case err := <-done:
		return err
	case <-time.After(asyncStepLimit):
		return fmt.Errorf("it did not end in %s", asyncStepLimit)
	}
}

// interrupted is do's end once its context is cancelled after wait: nil where
// it ended for that. DuckDB's own interrupt is that end, which the driver
// gives with no context.Canceled where it falls as the statement is prepared.
// Where running, only the interrupt is: the statement was under way, not
// refused before it began.
func interrupted(ctx context.Context, wait time.Duration, running bool, do func(ctx context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer time.AfterFunc(wait, cancel).Stop()
	err := do(ctx)
	if err == nil {
		return fmt.Errorf("cancelled after %s, it ended as if it was not", wait)
	}
	var stopped *duckdb.Error
	if errors.As(err, &stopped) && stopped.Type == duckdb.ErrorTypeInterrupt || !running && errors.Is(err, context.Canceled) {
		return nil
	}
	return fmt.Errorf("cancelled after %s, it ended with %w, want an interrupt", wait, err)
}

// A database on one thread, the caller's, with no async thread beside it
// still does all the store asks: what DuckDB hands to its async threads, the
// reads ahead of a scan of its own file and of Parquet, the caller runs. The
// rows are many row groups, and each read is of a file just opened, so none
// is answered from memory. A statement cancelled part way, a read, a write, a
// copy to Parquet and one a close waits for, ends too, and the database goes
// on.
//
// What it costs when this fails: a read or a write of a fleet's database
// waits for a thread that is not there and never ends, and the Engine's
// writer, every hook and every command wait behind it.
func TestADatabaseWithNoAsyncThreadStillDoesItsWork(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	folder := isolate.TempDir(t)
	path, kept := filepath.Join(folder, "record.duckdb"), filepath.Join(folder, "kept.duckdb")
	line := sealed(t, "acme", 1, "start", ledger.Genesis)
	const rows, left = 400_000, 80_000
	var w *Writer
	open := func() (err error) { w, err = OpenWriter(ctx, path); return err }
	reopen := func() error { return errors.Join(w.Close(), open()) }
	write := func(q string) error {
		return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, q)
			return err
		})
	}
	// whole reads every row and both columns of from, which must be n rows.
	whole := func(from string, n int64) error {
		var got, size int64
		if err := w.s.db.QueryRowContext(ctx, "SELECT count(*), sum(id % 7 + length(data)) FROM "+from).Scan(&got, &size); err != nil {
			return err
		}
		if got != n || size < 64*n {
			return fmt.Errorf("it read %d rows of %d bytes, want %d rows", got, size, n)
		}
		return nil
	}
	// endless is a read of every pair of rows, which takes hours.
	const endless = "SELECT sum(length(a.data || b.data)) AS n FROM calls a, calls b"
	const underWay = 300 * time.Millisecond
	readOn := func(ctx context.Context) error {
		var n sql.NullFloat64
		return w.s.db.QueryRowContext(ctx, endless).Scan(&n)
	}
	exec := func(ctx context.Context, q string) error { _, err := w.s.db.ExecContext(ctx, q); return err }
	var export string
	for _, step := range []struct {
		name string
		do   func() error
	}{
		{"open a new file", open},
		{"a write round", func() error {
			if err := w.Put(ctx, []spec.Fact{{Entity: "hub", Field: "state", Value: "idle", Source: "hooks", At: time.Unix(1, 0)}}, "hooks", "1"); err != nil {
				return err
			}
			if _, err := w.Append(ctx, line); err != nil {
				return err
			}
			return write(fmt.Sprintf("CREATE TABLE calls AS SELECT i AS id, md5(i::VARCHAR) || md5((i * 3)::VARCHAR) AS data FROM range(%d) t(i)", rows))
		}},
		{"a checkpoint", func() error { _, err := w.s.db.ExecContext(ctx, "CHECKPOINT"); return err }},
		{"a close and an open", reopen},
		{"a scan of the file", func() error { return whole("calls", rows) }},
		{"a close and an open before the reads side by side", reopen},
		{"four reads side by side", func() error {
			var wg sync.WaitGroup
			errs := make([]error, 4)
			for i := range errs {
				wg.Go(func() { errs[i] = whole("calls", rows) })
			}
			wg.Wait()
			return errors.Join(errs...)
		}},
		{"a sort of every row", func() error {
			return whole("(SELECT * FROM calls ORDER BY data LIMIT 1000000)", rows)
		}},
		{"reads interrupted, each of a file just opened", func() error {
			for _, wait := range []time.Duration{time.Millisecond, 5 * time.Millisecond, 20 * time.Millisecond, underWay} {
				if err := errors.Join(reopen(), interrupted(ctx, wait, wait == underWay, readOn)); err != nil {
					return err
				}
			}
			return nil
		}},
		{"a write interrupted", func() error {
			err := w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
				return errors.Join(errGivenUp, interrupted(ctx, underWay, true, func(ctx context.Context) error {
					_, err := tx.ExecContext(ctx, "CREATE TABLE pairs AS SELECT a.data || b.data AS data FROM calls a, calls b")
					return err
				}))
			})
			if err == nil {
				return errors.New("the write committed, want it rolled back")
			}
			if err.Error() != errGivenUp.Error() {
				return fmt.Errorf("the write ended with %w, want %w alone", err, errGivenUp)
			}
			var n int
			if err := w.s.db.QueryRowContext(ctx, "SELECT count(*) FROM duckdb_tables() WHERE table_name = 'pairs'").Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return errors.New("the interrupted write left its table")
			}
			return nil
		}},
		{"a copy to Parquet interrupted", func() error {
			return interrupted(ctx, underWay, true, func(ctx context.Context) error {
				return exec(ctx, "COPY (SELECT a.data || b.data AS data FROM calls a, calls b) TO '"+
					strings.ReplaceAll(filepath.Join(folder, "pairs.parquet"), "'", "''")+"' (FORMAT parquet)")
			})
		}},
		{"a close beside a read being interrupted", func() error {
			// The read holds its connection as the close begins, which
			// waits for it to be given back.
			c, err := w.s.db.Conn(ctx)
			if err != nil {
				return err
			}
			read := make(chan error, 1)
			go func() {
				read <- errors.Join(interrupted(ctx, underWay, true, func(ctx context.Context) error {
					var n sql.NullFloat64
					return c.QueryRowContext(ctx, endless).Scan(&n)
				}), c.Close())
			}()
			return errors.Join(w.Close(), <-read, open())
		}},
		{"a write and a scan after the interrupts", func() error {
			return errors.Join(write("UPDATE calls SET data = data WHERE id < 1000"), whole("calls", rows))
		}},
		{"the ledger's read", func() error {
			var out bytes.Buffer
			if err := w.LedgerLines(ctx, "", &out); err != nil {
				return err
			}
			if n := bytes.Count(out.Bytes(), []byte("\n")); n != 1 {
				return fmt.Errorf("it read %d lines, want 1", n)
			}
			return nil
		}},
		{"an export", func() (err error) { export, _, err = w.Export(ctx, "first"); return err }},
		{"the export's check", func() error { _, err := CheckExport(export); return err }},
		{"a scan of its Parquet", func() error {
			return whole("read_parquet('"+strings.ReplaceAll(filepath.Join(export, dataFolder, "calls.parquet"), "'", "''")+"')", rows)
		}},
		{"a compaction", func() error {
			if err := write(fmt.Sprintf("DELETE FROM calls WHERE id >= %d", left)); err != nil {
				return err
			}
			if _, err := w.s.db.ExecContext(ctx, "CHECKPOINT"); err != nil {
				return err
			}
			out, err := w.Compact(ctx, compactRule())
			if err == nil && out.Skipped != "" {
				err = errors.New("it was skipped: " + out.Skipped)
			}
			return err
		}},
		{"a backup", func() error { return w.Backup(ctx, kept) }},
		{"a restore", func() error {
			if err := w.Close(); err != nil {
				return err
			}
			_, err := Restore(ctx, kept, path, time.Unix(2, 0))
			return errors.Join(err, open())
		}},
		{"a scan of what was restored", func() error { return whole("calls", left) }},
		{"the last close", func() error { return w.Close() }},
	} {
		began := time.Now()
		if err := ended(step.do); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		t.Logf("%s: %s", step.name, time.Since(began).Round(time.Millisecond))
	}
}
