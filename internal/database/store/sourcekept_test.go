//go:build cgo

package store

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/schema/record"
)

// sourced is, of each table of w's database that has a source_id, how many
// rows name a source, and how many of those name one sources does not hold.
func sourced(t *testing.T, w *Writer) (named, lost map[string]int) {
	t.Helper()
	rows, err := w.s.db.QueryContext(t.Context(), `SELECT table_name FROM duckdb_columns()
		WHERE database_name = current_database() AND column_name = 'source_id' AND table_name IN (SELECT table_name FROM duckdb_tables())`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	named, lost = map[string]int{}, map[string]int{}
	for _, tb := range tables {
		named[tb] = rowCount(t, w, tb, `source_id IS NOT NULL`)
		if n := rowCount(t, w, tb, `source_id IS NOT NULL AND source_id NOT IN (SELECT id FROM sources)`); n > 0 {
			lost[tb] = n
		}
	}
	return named, lost
}

// Every row that names its source finds it in sources, in every table that
// has a source_id, after a sweep, after a compaction and after a restore.
// Each table holds an old row with a source of its own, which nothing else
// names and whose file is gone, so a source let go with its file is seen.
//
// What it costs when this fails: a kept fact says it was read from a file
// no row knows, so nobody can check it, and the file is read again as new.
func TestEveryRowFindsItsSourceAfterASweepACompactionAndARestore(t *testing.T) {
	t.Parallel()
	ctx, dir := t.Context(), isolate.TempDir(t)
	dirs := paths.Dirs{State: dir}
	w, err := OpenFleetWriter(ctx, dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	_, path, err := whereIs(ctx, w.s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.PutFacts(ctx, "acme", []spec.FactNote{longNote(300)}, nil); err != nil {
		t.Fatal(err)
	}
	aSession(t, w, "s-old", "old", old(), true)
	made := map[string]record.Table{}
	for _, tb := range record.Tables() {
		made[tb.Name] = tb
	}
	tables, _ := sourced(t, w)
	id := 1000 // past any the store gave
	for _, tb := range slices.Sorted(maps.Keys(tables)) {
		id++
		if err := w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
			insertRow(ctx, t, tx, made["sources"], map[string]any{"id": id, "machine": "box", "path": fmt.Sprintf("projects/acme/%d.jsonl", id), "gone_at": old()})
			insertRow(ctx, t, tx, made[tb], map[string]any{"source_id": id})
			return nil
		}); err != nil {
			t.Fatal(tb, err)
		}
	}
	whole := func(after string) {
		t.Helper()
		named, lost := sourced(t, w)
		if len(lost) > 0 {
			t.Errorf("after %s, rows whose source is not in sources, by table: %v", after, lost)
		}
		for tb := range tables {
			if made[tb].Class != record.ClassDetail && named[tb] == 0 {
				t.Errorf("after %s, %s holds no row that names a source, so it was not judged", after, tb)
			}
		}
	}
	whole("the writes")

	swept, err := w.Sweep(ctx, cutoff())
	if err != nil {
		t.Fatal(err)
	}
	var gone int64
	for _, s := range swept {
		gone += s.Deleted
	}
	if gone == 0 {
		t.Error("the sweep deleted nothing")
	}
	whole("a sweep")

	rule := compactRule()
	rule.MinFree = 0
	if got, err := w.Compact(ctx, rule); err != nil || got.Skipped != "" {
		t.Fatalf("the compaction did not run: %v %s", err, got.Skipped)
	}
	whole("a compaction")

	backup := filepath.Join(dir, "backup.duckdb")
	if err := w.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(ctx, backup, path, sweepDay()); err != nil {
		t.Fatal(err)
	}
	if w, err = OpenFleetWriter(ctx, dirs, "acme"); err != nil {
		t.Fatal(err)
	}
	whole("a restore")

	// the check sees a source that is gone
	sqlExec(t, w, `DELETE FROM sources WHERE id = ?`, id)
	if _, lost := sourced(t, w); len(lost) != 1 {
		t.Errorf("with one source deleted, the tables that lost theirs are %v, want one", lost)
	}
}
