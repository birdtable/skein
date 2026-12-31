package cmd

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fakeExports is skein-database's export as a test sets it, its asks recorded.
type fakeExports struct {
	asked []string
	err   error
}

func (f *fakeExports) Export(_ context.Context, fleet, name string) (spec.EngineExported, error) {
	f.asked = append(f.asked, fleet+" "+name)
	return spec.EngineExported{Folder: "/state/" + fleet + "/exports/" + name, Tables: []spec.ExportedTable{
		{Name: "events", File: "events.parquet", Rows: 3}, {Name: "content", File: "content.parquet", Rows: 1},
	}}, f.err
}

// export names the fleet and the export in a dry run and asks nothing (R1),
// its plan carrying the name, the time in UTC where none
// was given; a real one asks skein-database once and says each
// table's rows; a name with a path in it, a fleet that is no name, and a
// skein-database that does not answer each fail and export nothing.
//
// What it costs when this fails: a dry run that exports, one that
// exports under another name than the plan showed, or a person told an
// export was made when none was.
func TestExportPlansThenAsksTheDatabase(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineExports and con.DryRun()
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, State: root, Config: root}
	database := &fakeExports{}
	swap(t, &EngineExports, func(string) spec.EngineExports { return database })
	swap(t, &Typed, "")
	run := func(o ExportOptions) (string, int) {
		return capture(t, func() int { return Export(t.Context(), d, o) })
	}

	dryRun(t, true)
	out, code := run(ExportOptions{Fleet: "acme"})
	if code != 0 || len(database.asked) != 0 {
		t.Fatalf("a dry run: code %d, asked %v", code, database.asked)
	}
	says(t, "the plan", out, "acme's database to Parquet", "dry run, nothing written")
	if _, code := run(ExportOptions{Fleet: "../acme"}); code == 0 {
		t.Error("a fleet named by a path ended 0")
	}

	dryRun(t, false)
	if out, code = run(ExportOptions{Fleet: "acme"}); code != 0 || len(database.asked) != 1 || !regexp.MustCompile(`^acme \d{8}T\d{6}Z$`).MatchString(database.asked[0]) {
		t.Fatalf("the export: code %d, asked %v:\n%s", code, database.asked, out)
	}
	says(t, "the export", out, "events  3 rows", "content  1 rows", "/state/acme/exports/", "2 tables, 4 rows, checked")

	// data export names a new folder in --to, for the fleet of the roster
	// where none is given
	file := filepath.Join(root, "skein.toml")
	if err := os.WriteFile(file, []byte("fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[agents]\nhub = { kind = \"lead\", repo = \"me/acme\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	database.asked = nil
	if out, code = run(ExportOptions{Fleet: "acme", JSON: true}); code != ending.Code(ending.Usage) || len(database.asked) != 0 {
		t.Errorf("--json with: code %d, asked %v:\n%s", code, database.asked, out)
	}
	if out, code = run(ExportOptions{File: file, To: filepath.Join(root, "out")}); code != 0 || len(database.asked) != 1 ||
		!regexp.MustCompile(`^acme `+regexp.QuoteMeta(filepath.Join(root, "out", "acme-"))+`\d{8}T\d{6}Z$`).MatchString(database.asked[0]) {
		t.Fatalf("--to: code %d, asked %v:\n%s", code, database.asked, out)
	}

	database.err = spec.ErrDatabaseDown
	if out, code = run(ExportOptions{Fleet: "acme"}); code == 0 {
		t.Fatalf("skein-database down ended 0:\n%s", out)
	}
	says(t, "skein-database down", out, "skein-database does not answer", "nothing is exported")
}
