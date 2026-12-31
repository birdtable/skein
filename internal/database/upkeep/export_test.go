//go:build cgo

package upkeep

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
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
	b := Databases{Dirs: paths.Dirs{Home: root, State: root, Config: root}}
	db, err := store.OpenFleetWriter(t.Context(), b.Dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Put(t.Context(), []spec.Fact{{Entity: "hub", Field: "state", Value: "idle", Source: "hooks",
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

// A fleet's database that does not open is exported as it is, and its file is
// left as it was.
//
// What it costs when this fails: a person whose database a newer skein wrote,
// or whose step failed, can't get their rows out.
func TestADatabaseThatDoesNotOpenIsExportedAsItIs(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	b := Databases{Dirs: paths.Dirs{Home: root, State: root, Config: root}}
	db, err := store.OpenFleetWriter(t.Context(), b.Dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Put(t.Context(), []spec.Fact{{Entity: "hub", Field: "state", Value: "idle", Source: "hooks",
		At: time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)}}, "hooks", "1"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	p, err := b.Dirs.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(root, "out")
	a, _ := ordered(t, &Keeper{Disk: b, Host: "box", Say: t.Logf}, "fleet-acme", "Export", opening{err: store.ErrNewer}, folder)
	if a.Refused != nil {
		t.Fatalf("the export is refused: %+v", a.Refused)
	}
	m, err := store.CheckExport(folder)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(m.Tables, func(tb store.ExportedTable) bool { return tb.Name == "facts" && tb.Rows == 1 }) {
		t.Errorf("the export holds %+v, want the one fact", m.Tables)
	}
	after, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("the export wrote to the database's file")
	}
}
