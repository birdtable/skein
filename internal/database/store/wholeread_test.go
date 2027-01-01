//go:build cgo

package store

import (
	"context"
	"io"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A read of a fleet's whole database gives back the blocks it read as it
// ends, the last of them where several run, and the database's memory limit
// is what it was.
//
// What it costs when this fails: a fleet's first round reads its whole
// ledger, and the blocks stay in memory for as long as the fleet runs, 348 MB
// of a 640 MB file; or the limit stays low, and a statement that needs more
// is refused.
func TestAWholeReadGivesItsBlocksBack(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	const bound, least = 256 << 20, 8 << 20
	w, err := OpenFleetWriterOn(ctx, paths.Dirs{State: isolate.TempDir(t)}, "acme", spec.DatabaseShare{Threads: 1, Memory: bound})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	w.s.hot.least = least
	for _, q := range []string{
		`CREATE TEMP TABLE kept AS SELECT i, encode('{"reason":"' || string_agg(sha256(i || '-' || k), '') || '"}') AS bytes FROM range(1, 9001) t(i), range(64) u(k) GROUP BY i`,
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
	limit, _, err := w.Memory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	blocks := func() (n int64) {
		t.Helper()
		if err := w.s.db.QueryRowContext(ctx, `SELECT memory_usage_bytes FROM duckdb_memory() WHERE tag = 'BASE_TABLE'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	backups := isolate.TempDir(t)
	for name, read := range map[string]func(context.Context) error{
		"the ledger from its start": func(ctx context.Context) error { return w.LedgerAfter(ctx, "box", 0, io.Discard) },
		"a backup": func(ctx context.Context) error {
			return w.Backup(ctx, filepath.Join(backups, strconv.FormatInt(time.Now().UnixNano(), 10)))
		},
		"a sweep": func(ctx context.Context) error { _, err := w.Sweep(ctx, time.Now()); return err },
	} {
		// every block of the payloads, as a whole read leaves them
		fill := func() {
			t.Helper()
			var n int64
			if err := w.s.db.QueryRowContext(ctx, `SELECT count(DISTINCT md5(bytes)) FROM content`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n := blocks(); n < 2*least {
				t.Fatalf("a read of every payload holds %d bytes of blocks, want over %d for the test to say anything", n, 2*least)
			}
		}
		end := w.s.hot.whole(w.s.db)
		fill()
		if err := read(ctx); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if n := blocks(); n < 2*least {
			t.Errorf("%s gave blocks back, %d bytes left, while another whole read ran", name, n)
		}
		if err := end(ctx); err != nil {
			t.Error(err)
		}
		if n := blocks(); n > least {
			t.Errorf("%s and another whole read left %d bytes of blocks, want %d at most", name, n, least)
		}
		fill()
		if err := read(ctx); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if n := blocks(); n > least {
			t.Errorf("%s left %d bytes of blocks, want %d at most", name, n, least)
		}
		if got, _, err := w.Memory(ctx); err != nil || got != limit {
			t.Errorf("%s: the memory limit is %s, %v, want %s as before", name, got, err, limit)
		}
	}
}
