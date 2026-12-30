//go:build cgo

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The engine's export of a fleet's database writes each table to Parquet
// beside the database, checks the folder against its sum, and answers the
// checked manifest: a fact put is one row of facts. A data file changed
// after the export is found by the check, and the same name is refused.
//
// What it costs when this fails: a person is handed files that are not the
// fleet's rows, with an answer that says they were checked.
func TestTheEngineExportsAFleetsDatabaseAndChecksIt(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	b := databases{dirs: paths.Dirs{Home: root, State: root, Config: root}}
	db, err := b.Fleet(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	w := db.(*store.Writer) //nolint:forcetypeassert // the cgo build opens a fleet through its writer
	if err := w.Put(t.Context(), []spec.Fact{{Entity: "hub", Field: "state", Value: "idle", Source: "hooks",
		At: time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)}}, "hooks", "1"); err != nil {
		t.Fatal(err)
	}
	got, err := b.Export(t.Context(), db, "first")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]int64{}
	for _, tb := range got.Tables {
		rows[tb.Name] = tb.Rows
	}
	if n, ok := rows["facts"]; !ok || n != 1 || filepath.Base(got.Folder) != "first" {
		t.Errorf("the export answers %+v, want facts 1 in a folder first", got)
	}
	if _, err := b.Export(t.Context(), db, "first"); err == nil {
		t.Error("a second export of the same name was made")
	}
	if err := os.WriteFile(filepath.Join(got.Folder, "data", "events.parquet"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CheckExport(got.Folder); err == nil {
		t.Error("the check took an export whose data was changed")
	}
}
