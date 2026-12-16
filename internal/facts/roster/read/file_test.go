package read

import (
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tomllines"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// mib is the cap the tests hold the reader to, written out: a test that took
// it from MaxFile would move with the cap it checks.
const mib = 1 << 20

// docLines is every key of d's tables with the line its Value holds, by the
// dotted path config shows it under: an [[x]] block's keys are x[0].k, and a
// list's items are not keys.
func docLines(t *spec.Table, under string, out map[string]int) {
	for _, e := range t.Entries {
		path := e.Key
		if under != "" {
			path = under + "." + e.Key
		}
		out[path] = e.Value.Line
		switch e.Value.Kind {
		case spec.ValueTable:
			docLines(e.Value.Table, path, out)
		case spec.ValueTables:
			for i, tb := range e.Value.Tables {
				p := path + "[" + strconv.Itoa(i) + "]"
				out[p] = tb.Line
				docLines(tb, p, out)
			}
		case spec.ValueAbsent, spec.ValueString, spec.ValueInt, spec.ValueFloat, spec.ValueBool, spec.ValueDatetime, spec.ValueList:
			// a scalar or a list: the key's line, set above
		}
	}
}

// writeFile puts body in a file of dir's and answers its path.
func writeFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// What it costs when this fails: config show names a key at the wrong line,
// or a missing machine.toml stops a start, or a syntax error names no line,
// or a file of any size is read whole into memory.
func TestFile(t *testing.T) {
	t.Parallel()
	t.Run("acme's lines are the lines config show prints", fileLinesAreConfigShows)
	t.Run("every kind of value, and an array of tables", fileHoldsEveryKind)
	t.Run("an absent file is a Doc, not an error", fileMissingIsADoc)
	t.Run("a syntax error names the file and the line", fileSyntaxErrorNamesLine)
	t.Run("a file over the cap is refused, naming it", fileOverCapIsRefused)
	t.Run("a file at the cap is read", fileAtCapIsRead)
	t.Run("a path that is a folder is an error, not a missing file", fileFolderIsAnError)
}

// The case: acme's lines are the lines config show prints.
func fileLinesAreConfigShows(t *testing.T) {
	t.Parallel()
	path := "../../../tooling/fixtures/acme/skein.toml"
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := File(path, Project)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Missing || doc.Path != path || doc.Level != Project {
		t.Fatalf("doc %q level %q missing %v", doc.Path, doc.Level, doc.Missing)
	}
	got := map[string]int{}
	docLines(&doc.Root, "", got)
	want := tomllines.KeyLines(src)
	if !maps.Equal(got, want) {
		t.Errorf("the Doc's lines differ from formation's:\n got %v\nwant %v", got, want)
	}
	if len(got) < 20 {
		t.Errorf("%d keys read from acme's roster: the oracle holds nothing", len(got))
	}
	if v, ok := doc.Lookup("project"); !ok || v.Kind != spec.ValueString || v.Str != "acme" || v.Line != 3 {
		t.Errorf("project is %+v (%v)", v, ok)
	}
	if v, ok := doc.Lookup("cap"); !ok || v.Kind != spec.ValueInt || v.Int != 12 {
		t.Errorf("cap is %+v (%v)", v, ok)
	}
	if v, ok := doc.Lookup("states.paused.unattended"); !ok || v.Kind != spec.ValueBool || !v.Bool {
		t.Errorf("states.paused.unattended is %+v (%v)", v, ok)
	}
	if v, ok := doc.Lookup("states.building.roles"); !ok || v.Kind != spec.ValueList || len(v.List) != 1 || v.List[0].Str != "*" {
		t.Errorf("states.building.roles is %+v (%v)", v, ok)
	}
}

// The case: every kind of value, and an array of tables.
func fileHoldsEveryKind(t *testing.T) {
	t.Parallel()
	p := writeFile(t, isolate.TempDir(t), "x.toml", "n = 1\nf = 2.5\nd = 2026-12-06\nt = 07:30:00\nl = 2026-12-06T07:30:00\nz = 2026-12-06T07:30:00Z\n[a]\nb = true\n[[agent]]\nname = \"one\"\n[[agent]]\nname = \"two\"\n")
	doc, err := File(p, "agent")
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]spec.Value{
		"n":              {Kind: spec.ValueInt, Line: 1, Int: 1},
		"f":              {Kind: spec.ValueFloat, Line: 2, Float: 2.5},
		"d":              {Kind: spec.ValueDatetime, Line: 3, Str: "2026-12-06"},
		"t":              {Kind: spec.ValueDatetime, Line: 4, Str: "07:30:00"},
		"l":              {Kind: spec.ValueDatetime, Line: 5, Str: "2026-12-06T07:30:00"},
		"z":              {Kind: spec.ValueDatetime, Line: 6, Str: "2026-12-06T07:30:00Z"},
		"a.b":            {Kind: spec.ValueBool, Line: 8, Bool: true},
		"agent.1.name":   {Kind: spec.ValueString, Line: 12, Str: "two"},
		"agent.0.name":   {Kind: spec.ValueString, Line: 10, Str: "one"},
		"agent":          {Kind: spec.ValueTables, Line: 9},
		"a":              {Kind: spec.ValueTable, Line: 7},
		"agent.0":        {Kind: spec.ValueTable, Line: 9},
		"agent.1":        {Kind: spec.ValueTable, Line: 11},
		"a.b.unreadable": {},
	} {
		got, ok := doc.Lookup(path)
		if want.Kind == spec.ValueAbsent {
			if ok {
				t.Errorf("%s: found %+v where nothing is", path, got)
			}
			continue
		}
		if !ok || got.Kind != want.Kind || got.Line != want.Line || got.Str != want.Str || got.Int != want.Int || got.Float != want.Float || got.Bool != want.Bool {
			t.Errorf("%s: %+v (%v), want %+v", path, got, ok, want)
		}
	}
	if got := doc.Root.Keys(); strings.Join(got, ",") != "n,f,d,t,l,z,a,agent" {
		t.Errorf("keys in file order: %v", got)
	}
}

// The case: an absent file is a Doc, not an error.
func fileMissingIsADoc(t *testing.T) {
	t.Parallel()
	p := filepath.Join(isolate.TempDir(t), "machine.toml")
	doc, err := File(p, "machine")
	if err != nil {
		t.Fatal(err)
	}
	if !doc.Missing || doc.Path != p || doc.Level != "machine" || len(doc.Root.Entries) != 0 {
		t.Errorf("doc %+v", doc)
	}
	if _, ok := doc.Lookup("cap"); ok {
		t.Error("a missing Doc answers a key")
	}
}

// The case: a syntax error names the file and the line.
func fileSyntaxErrorNamesLine(t *testing.T) {
	t.Parallel()
	p := writeFile(t, isolate.TempDir(t), "skein.toml", "project = \"acme\"\ncap = 12\nlauncher = \n")
	_, err := File(p, Project)
	if err == nil || !strings.HasPrefix(err.Error(), p+":3: ") {
		t.Errorf("error %v, want it to begin %s:3:", err, p)
	}
}

// The case: a file over the cap is refused, naming it.
func fileOverCapIsRefused(t *testing.T) {
	t.Parallel()
	p := writeFile(t, isolate.TempDir(t), "big.toml", "# "+strings.Repeat("x", mib)+"\n")
	_, err := File(p, Project)
	if err == nil || !strings.Contains(err.Error(), p) || !strings.Contains(err.Error(), "a config file may hold") {
		t.Errorf("error %v", err)
	}
}

// The case: a file at the cap is read.
func fileAtCapIsRead(t *testing.T) {
	t.Parallel()
	body := "a = 1\n# " + strings.Repeat("x", mib-len("a = 1\n# ")) + "\n"
	body = body[:mib]
	p := writeFile(t, isolate.TempDir(t), "edge.toml", body)
	if _, err := File(p, Project); err != nil {
		t.Errorf("a file of exactly %d bytes: %v", mib, err)
	}
}

// The case: a path that is a folder is an error, not a missing file.
func fileFolderIsAnError(t *testing.T) {
	t.Parallel()
	doc, err := File(isolate.TempDir(t), Project)
	if err == nil || doc.Missing {
		t.Errorf("a folder read: missing %v, error %v", doc.Missing, err)
	}
}
