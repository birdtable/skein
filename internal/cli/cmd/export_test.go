package cmd

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fakeExports is the Engine's export as a test sets it, its asks recorded.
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
// its --apply line carrying the name it planned, the time in UTC where none
// was given; with --apply it asks the Engine once and says each table's
// rows; a name with a path in it, a fleet that is no name, and the Engine
// down each fail and export nothing.
//
// What it costs when this fails: a dry run that exports, an --apply that
// exports under another name than the plan showed, or a person told an
// export was made when the Engine made none.
func TestExportPlansThenAsksTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineExports and con.DryRun()
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, State: root, Config: root}
	engine := &fakeExports{}
	swap(t, &EngineExports, func(string) spec.EngineExports { return engine })
	swap(t, &Typed, "")
	run := func(o ExportOptions) (string, int) {
		return capture(t, func() int { return Export(t.Context(), d, o) })
	}

	dryRun(t, true)
	out, code := run(ExportOptions{Fleet: "acme"})
	if code != 0 || len(engine.asked) != 0 {
		t.Fatalf("a dry run: code %d, asked %v", code, engine.asked)
	}
	says(t, "the plan", out, "acme's database to Parquet", "--apply")
	if !regexp.MustCompile(`export acme --name "\d{8}T\d{6}Z" --apply`).MatchString(out) {
		t.Errorf("the plan's --apply line does not carry the name it planned:\n%s", out)
	}
	for _, bad := range []ExportOptions{{Fleet: "acme", Name: "../out"}, {Fleet: "acme", Name: "a/b"}, {Fleet: "../acme"}} {
		if _, code := run(bad); code == 0 {
			t.Errorf("%+v ended 0", bad)
		}
	}

	dryRun(t, false)
	if out, code = run(ExportOptions{Fleet: "acme", Name: "first"}); code != 0 || !slices.Equal(engine.asked, []string{"acme first"}) {
		t.Fatalf("--apply: code %d, asked %v:\n%s", code, engine.asked, out)
	}
	says(t, "the export", out, "events  3 rows", "content  1 rows", "/state/acme/exports/first", "2 tables, 4 rows, checked")

	// data export names a new folder in --to, for the fleet of the roster
	// where none is given
	file := filepath.Join(root, "skein.toml")
	if err := os.WriteFile(file, []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[agents]\nhub = { kind = \"lead\", repo = \"me/acme\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	engine.asked = nil
	if out, code = run(ExportOptions{Fleet: "acme", Data: true, JSON: true}); code != ending.Code(ending.Usage) || len(engine.asked) != 0 {
		t.Errorf("--json with --apply: code %d, asked %v:\n%s", code, engine.asked, out)
	}
	if out, code = run(ExportOptions{File: file, To: filepath.Join(root, "out"), Data: true}); code != 0 || len(engine.asked) != 1 ||
		!regexp.MustCompile(`^acme `+regexp.QuoteMeta(filepath.Join(root, "out", "acme-"))+`\d{8}T\d{6}Z$`).MatchString(engine.asked[0]) {
		t.Fatalf("--to: code %d, asked %v:\n%s", code, engine.asked, out)
	}

	engine.err = spec.ErrEngineDown
	if out, code = run(ExportOptions{Fleet: "acme", Name: "second"}); code == 0 {
		t.Fatalf("the Engine down ended 0:\n%s", out)
	}
	says(t, "the Engine down", out, "skein-engine does not answer", "nothing is exported")
}
