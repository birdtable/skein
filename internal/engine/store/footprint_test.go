//go:build cgo

package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fleet's database reads what DuckDB holds of it: memory by tag, the
// largest first, the total above 0 once it holds rows, and its temporary
// files; and its file and write-ahead log are read apart, a log that is not
// there being 0 bytes.
//
// What it costs when this fails: the Engine's answer says a database holds
// nothing in memory, or can't say which of its parts holds the gigabyte.
func TestADatabaseReadsWhatItHoldsInMemoryAndOnDisk(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	w, err := OpenFleetWriter(t.Context(), d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	if err := w.queue(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `CREATE TABLE held AS SELECT range AS n, repeat('x', 64) AS s FROM range(100000)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	m, err := w.Footprint(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if m.Total() <= 0 || len(m.Tags) == 0 {
		t.Fatalf("a database holding 100,000 rows read %+v", m)
	}
	for i := 1; i < len(m.Tags); i++ {
		if m.Tags[i].Bytes > m.Tags[i-1].Bytes {
			t.Errorf("tags not largest first: %+v", m.Tags)
		}
	}
	if m.TempFiles != 0 || m.TempBytes != 0 {
		t.Errorf("a database under its memory limit read %d temporary files of %d bytes", m.TempFiles, m.TempBytes)
	}

	p, err := d.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	file, wal, err := FileSizes(p)
	if err != nil || file <= 0 {
		t.Fatalf("FileSizes = %d, %d, %v", file, wal, err)
	}
	if fi, err := os.Stat(p + ".wal"); err == nil && fi.Size() != wal {
		t.Errorf("the log read %d bytes, the file holds %d", wal, fi.Size())
	}
	lone := filepath.Join(isolate.TempDir(t), "lone.duckdb")
	if err := os.WriteFile(lone, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	if file, wal, err := FileSizes(lone); err != nil || file != 5 || wal != 0 {
		t.Errorf("a database with no log read %d, %d, %v; want 5, 0, nil", file, wal, err)
	}
	if _, _, err := FileSizes(filepath.Join(filepath.Dir(lone), "none.duckdb")); err == nil {
		t.Error("a database that is not there read no error")
	}
}
