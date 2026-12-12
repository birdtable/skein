package repo

import (
	"fmt"
	"go/version"
	"path"
	"strings"
	"testing"
)

// skein is one module. The record schema is a package of it, not a
// module of its own reached through a replace (operator, 14 and 30 Nov),
// so go install takes skein at a tag, go.layout.3's ban on a replace
// holds, and the tests member's ./... runs the schema's tests with the rest.
// The go line is at least 1.27.5, which fixes GO-2026-7052 (and 1.27.4's
// GO-2026-6859 and GO-2026-6809), with no toolchain line beside it.
// TestTheSchemaImportsNothingOfSkeins holds the boundary the fold keeps.
//
// What it costs when this fails: go install refuses skein at a tag, the
// schema's tests run in no gate, or govulncheck reads a standard library
// older than the one the fleet builds with.
func TestSkeinIsOneModule(t *testing.T) {
	tree, err := treeOnce()
	if err != nil {
		t.Fatal(err)
	}
	for rel := range tree {
		if base := path.Base(rel); (base == "go.mod" || base == "go.work") && rel != "go.mod" && !strings.Contains(rel, "testdata/") {
			t.Errorf("%s is tracked: skein is one module, its go.mod the root's", rel)
		}
	}
	goLine, faults := goModFaults(string(tree["go.mod"].Data))
	for _, f := range faults {
		t.Error(f)
	}
	if goLine == "" {
		t.Fatal("go.mod has no go line")
	}
	if version.Compare("go"+goLine, "go1.27.5") < 0 {
		t.Errorf("go.mod says go %s, below 1.27.5, which fixes GO-2026-7052", goLine)
	}
	module, imports := goImports(t)
	for _, p := range []string{"schema", "schema/record", "schema/ddl"} {
		if _, ok := imports[module+"/"+p]; !ok {
			t.Errorf("go list ./... does not reach %s, so the tests member leaves its tests out", p)
		}
	}
}

// goModFaults is go.mod's go line and what in it stops go install of
// skein at a tag: go install pkg@version refuses a module whose
// go.mod holds a replace or an exclude, single or in a block, since either
// reads it otherwise than as the main module; and a toolchain line, which
// the go line alone should decide.
func goModFaults(gomod string) (goLine string, faults []string) {
	for line := range strings.Lines(gomod) {
		f := strings.Fields(strings.SplitN(line, "//", 2)[0])
		switch {
		case len(f) == 0:
		case f[0] == "replace" || f[0] == "exclude":
			faults = append(faults, fmt.Sprintf("go.mod holds %q: go install of a module with a %s refuses it at a tag", strings.TrimSpace(line), f[0]))
		case f[0] == "toolchain":
			faults = append(faults, fmt.Sprintf("go.mod holds %q: the go line alone selects the toolchain", strings.TrimSpace(line)))
		case f[0] == "go" && len(f) == 2:
			goLine = f[1]
		}
	}
	return goLine, faults
}

// The go.mod rule against planted files: each directive go install
// refuses is found, single and as a block, and a go.mod that merely names
// one in a comment or a module path is not.
//
// What it costs when this fails: a replace or an exclude lands, and
// go install github.com/birdtable/skein/cmd/skein@<tag> refuses the release,
// which is how skein's public reader installs it.
func TestTheGoModRuleFindsWhatStopsGoInstall(t *testing.T) {
	t.Parallel()
	const head = "module example.com/skein\n\ngo 1.27.4\n\nrequire example.com/replacer v1.0.0 // replace nothing\n"
	for body, want := range map[string]int{
		"":                                       0,
		"replace example.com/a => ./a\n":         1,
		"replace (\n\texample.com/a => ./a\n)\n": 1,
		"exclude example.com/b v1.0.0\n":         1,
		"exclude (\n\texample.com/b v1.0.0\n)\n": 1,
		"toolchain go1.27.4\n":                   1,
		"// replace example.com/a => ./a\n":      0,
	} {
		goLine, faults := goModFaults(head + body)
		if goLine != "1.27.4" || len(faults) != want {
			t.Errorf("%q: go line %q, faults %q, want %d", body, goLine, faults, want)
		}
	}
}
