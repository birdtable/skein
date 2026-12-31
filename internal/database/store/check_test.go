//go:build cgo

package store

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A check reads every table whole: it counts a sound one's rows, and names
// the one whose data is damaged in the file, with why, beside the others.
//
// What it costs when this fails: a damaged table reads as sound until the
// read that needs it, by which time its good backups are gone.
func TestACheckNamesTheDamagedTable(t *testing.T) {
	t.Parallel()
	const page, block = 4096, 256 << 10 // DuckDB's: three pages of header, then the blocks
	path := filepath.Join(isolate.TempDir(t), "fleet.duckdb")
	w, err := OpenWriter(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	facts := make([]spec.Fact, 3000)
	for i := range facts {
		facts[i] = spec.Fact{Entity: fmt.Sprintf("builder-%d", i), Field: "state", Value: "idle", Source: "hooks", At: time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)}
	}
	if err := w.Put(t.Context(), facts, "hooks", "2"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.db.ExecContext(t.Context(), "CHECKPOINT"); err != nil {
		t.Fatal(err)
	}
	var at int64
	if err := w.s.db.QueryRowContext(t.Context(),
		"SELECT min(block_id) FROM pragma_storage_info('facts') WHERE persistent AND block_id >= 0 AND column_name = 'entity'").Scan(&at); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]spec.CheckedTable {
		t.Helper()
		got, err := w.Check(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		by := map[string]spec.CheckedTable{}
		for _, c := range got.Tables {
			by[c.Table] = c
		}
		return by
	}
	sound := read()
	if got := sound["facts"]; got.Rows != int64(len(facts)) || got.Error != "" {
		t.Errorf("the sound table reads %+v, want its %d rows", got, len(facts))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte("damaged"), 3*page+at*block+block/64); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if w, err = OpenWriter(t.Context(), path); err != nil {
		t.Fatalf("the damage kept the database from opening, so this test checks nothing: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })
	damaged := read()
	if damaged["facts"].Error == "" {
		t.Errorf("the damaged table reads %+v, want why it can't be read", damaged["facts"])
	}
	if len(damaged) != len(sound) {
		t.Errorf("it answers %d tables once one is damaged, want all %d", len(damaged), len(sound))
	}
}
