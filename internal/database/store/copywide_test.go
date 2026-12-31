//go:build cgo

package store

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A database whose rows are 32 KiB or 128 KiB wide is backed up and compacted
// within its bound while the writes beside it go on, and what the copy holds
// is what was there, in its order, its sequence going on from where it was,
// in the backup and in the compacted database alike.
//
// What it costs when this fails: a fleet that keeps large contents is never
// backed up nor made smaller, and a write beside the copy is lost for want
// of memory; or its rows come back changed, missing or in another order.
func TestACopyOfRowsTooWideToWriteOutAtOnceFitsTheBound(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		kib    int
		memory int64
	}{{32, 118 << 20}, {128, spec.DefaultFleetDatabaseMemory}} {
		t.Run(fmt.Sprintf("%d KiB", c.kib), func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			dirs := paths.Dirs{State: isolate.TempDir(t)}
			// The rows are written under a wider bound, as a live database takes
			// them in a few at a time.
			made, err := OpenFleetWriterOn(ctx, dirs, "acme", spec.DatabaseShare{Threads: 2, Memory: 1 << 30})
			if err != nil {
				t.Fatal(err)
			}
			writeSQL(t, made, `CREATE SEQUENCE kept_id`)
			writeSQL(t, made, `CREATE TABLE "wide ""rows""" (id BIGINT PRIMARY KEY DEFAULT nextval('kept_id'), data VARCHAR CHECK (length(data) > 0))`)
			writeSQL(t, made, `CREATE TABLE calls (id BIGINT DEFAULT 1, ts TIMESTAMP, kind VARCHAR, data VARCHAR)`)
			rows, batch := 60*1024/c.kib, 4096/c.kib
			for from := 0; from < rows; from += batch {
				writeSQL(t, made, `INSERT INTO "wide ""rows""" (data) SELECT array_to_string([md5(i::VARCHAR || '-' || j::VARCHAR) FOR j IN range($3::BIGINT)], '')
					FROM range($1::BIGINT, $2::BIGINT) t(i)`, from, min(from+batch, rows), c.kib*32)
			}
			want := wideRows(t, made)
			if err := made.Close(); err != nil {
				t.Fatal(err)
			}
			w, err := OpenFleetWriterOn(ctx, dirs, "acme", spec.DatabaseShare{Threads: 2, Memory: c.memory})
			if err != nil {
				t.Fatal(err)
			}
			// Ids given since the database was opened count too.
			writeSQL(t, w, `INSERT INTO "wide ""rows""" (data) VALUES ('since')`)
			beside := writeOn(t, w)
			bak := filepath.Join(isolate.TempDir(t), "acme.bak")
			if err := w.Backup(ctx, bak); err != nil {
				t.Errorf("back up: %v", err)
			}
			rule := compactRule()
			rule.MinFree = 0
			if out, err := w.Compact(ctx, rule); err != nil || out.Skipped != "" {
				t.Errorf("compact: %+v, %v", out, err)
			}
			beside.end(t)
			if got := nextWideID(t, bak); got != int64(rows+2) {
				t.Errorf("the backup gives its next row the id %d, want %d", got, rows+2)
			}
			writeSQL(t, w, `INSERT INTO "wide ""rows""" (data) VALUES ('next')`)
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			if made, err = OpenFleetWriterOn(ctx, dirs, "acme", spec.DatabaseShare{Threads: 2, Memory: 1 << 30}); err != nil {
				t.Fatal(err)
			}
			want = append(want, fmt.Sprintf("%d %x", rows+1, sha256.Sum256([]byte("since"))), fmt.Sprintf("%d %x", rows+2, sha256.Sum256([]byte("next"))))
			if got := wideRows(t, made); !slices.Equal(got, want) {
				t.Errorf("the compacted database's %d wide rows are not the %d that were written, in their order", len(got), len(want))
			}
			if err := made.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// nextWideID is the id the database file at path gives a wide row added to it.
func nextWideID(t *testing.T, path string) (id int64) {
	t.Helper()
	db, _, err := connectHot(t.Context(), path, spec.DatabaseShare{Threads: 2, Memory: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(db.QueryRowContext(t.Context(), `INSERT INTO "wide ""rows""" (data) VALUES ('next') RETURNING id`).Scan(&id), db.Close()); err != nil {
		t.Errorf("add a row to the backup: %v", err)
	}
	return id
}

// wideRows is the id and the sum of each wide row of w, in the rows' order.
func wideRows(t *testing.T, w *Writer) (out []string) {
	t.Helper()
	rs, err := w.s.db.QueryContext(t.Context(), `SELECT id || ' ' || sha256(data) FROM "wide ""rows""" ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rs.Close(); err != nil {
			t.Error(err)
		}
	}()
	for rs.Next() {
		var s string
		if err := rs.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rs.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Every row of a wide table falls in one range, and a range comes to
// rangeBytes at most unless it is one row, whatever the segments say.
//
// What it costs when this fails: a copy leaves rows out or holds them twice,
// or takes a range the database's bound has no room for.
func TestAWideTableIsCutIntoRangesThatFit(t *testing.T) {
	t.Parallel()
	const kib = 1 << 10
	for _, c := range []struct {
		name string
		segs []segment
		last int64
		want []int64
	}{
		{"wide rows after narrow ones", []segment{{"data", 0, 1000, 10, 10_000}, {"data", 1000, 1016, 1024 * kib, 16 * 1024 * kib}}, 1015, []int64{1007, 1015}},
		{"one row past a range", []segment{{"data", 0, 3, 2 * rangeBytes, 6 * rangeBytes}}, 2, []int64{1, 2}},
		{"two wide columns", []segment{{"a", 0, 4, rangeBytes / 2, 2 * rangeBytes}, {"b", 0, 4, rangeBytes / 2, 2 * rangeBytes}}, 3, []int64{1, 2, 3}},
		{"a group of deleted rows dropped", []segment{{"data", 0, 2, rangeBytes / 2, rangeBytes}}, 5, []int64{2, 4}},
		{"all in one", []segment{{"data", 0, 100, 8 * kib, 800 * kib}}, 99, nil},
	} {
		if got := cuts(c.segs, c.last); !slices.Equal(got, c.want) {
			t.Errorf("%s: cut at %d, want %d", c.name, got, c.want)
		}
	}
}

// A copy that fails while its schema is written out leaves nothing the next
// one stumbles on.
//
// What it costs when this fails: one full disk, and the fleet is not backed
// up again until its database is closed and opened.
func TestASchemaThatCouldNotBeWrittenOutLeavesTheNextCopyFree(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, path := sweptDB(t)
	out := func(dir string) error {
		tx, err := w.s.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		return errors.Join(exportSchema(ctx, tx, dir), tx.Rollback())
	}
	if err := out(filepath.Join(isolate.TempDir(t), "elsewhere")); err == nil {
		t.Fatal("a schema was written outside the database's folder")
	}
	for range 2 {
		if err := out(path + partSuffix + exportSuffix); err != nil {
			t.Errorf("write the schema out after a failure: %v", err)
		}
	}
}
