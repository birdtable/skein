package repo

// The TOML libraries are imported by a list that only
// shrinks, and ends as facts/roster/read and facts/roster/edit. testdata/toml-baseline holds
// one shard per package (the folder's name), a path to a line, for each non-test file that
// imports pelletier/go-toml or npikall/toml-edit today (BurntSushi/toml is gone). A new
// importer fails, and so does a line no file justifies any more, so each move to facts/roster
// deletes its line.

import (
	"bufio"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// tomlHome are the packages the move ends in (hard rule 1): an importer there needs no line.
var tomlHome = []string{"internal/facts/roster/read", "internal/facts/roster/edit"}

// tomlLibs are the import paths of the libraries, each also as a prefix (go-toml/v2).
func tomlLibs() []string {
	return []string{"github.com/pelletier/go-toml", "github.com/npikall/toml-edit"}
}

// importsToml is whether src imports one of the TOML libraries.
func importsToml(name string, src []byte) (bool, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly)
	if err != nil {
		return false, err
	}
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value) //nolint:errcheck // a parsed import's path is quoted
		for _, lib := range tomlLibs() {
			if p == lib || strings.HasPrefix(p, lib+"/") {
				return true, nil
			}
		}
	}
	return false, nil
}

// tomlFaults compares importers, the module-relative paths of the files that import a library
// now, with baseline, a shard (the name of the package's folder) to the paths it holds.
func tomlFaults(importers []string, baseline map[string][]string) []string {
	var out []string
	held := map[string]string{}
	for shard, ps := range baseline {
		for _, p := range ps {
			held[p] = shard
		}
	}
	for _, p := range importers {
		if slices.Contains(tomlHome, path.Dir(p)) {
			continue
		}
		shard, ok := held[p]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("%s imports a TOML library, and testdata/toml-baseline/%s.txt holds no line for it: read the file through facts/roster, or take the import out", p, path.Base(path.Dir(p))))
		case shard != path.Base(path.Dir(p)):
			out = append(out, fmt.Sprintf("%s is in testdata/toml-baseline/%s.txt, and belongs in %s.txt", p, shard, path.Base(path.Dir(p))))
		}
	}
	for p, shard := range held {
		if !slices.Contains(importers, p) {
			out = append(out, fmt.Sprintf("testdata/toml-baseline/%s.txt holds %s, which imports no TOML library now: delete its line, the baseline only shrinks", shard, p))
		}
	}
	slices.Sort(out)
	return out
}

// tomlBaseline reads every shard of testdata/toml-baseline.
func tomlBaseline(t *testing.T) map[string][]string {
	t.Helper()
	dir := filepath.Join("testdata", "toml-baseline")
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, e := range ents {
		shard, ok := strings.CutSuffix(e.Name(), ".txt")
		if !ok {
			t.Errorf("testdata/toml-baseline/%s is no shard", e.Name())
			continue
		}
		f, err := os.Open(filepath.Join(dir, e.Name())) //nolint:gosec // a tracked file of the repo
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if l := strings.TrimSpace(sc.Text()); l != "" && !strings.HasPrefix(l, "#") {
				out[shard] = append(out[shard], l)
			}
		}
		if err := sc.Err(); err != nil {
			t.Fatal(err)
		}
		_ = f.Close() //nolint:errcheck // read only
	}
	return out
}

// What it costs when this fails: a package reads a TOML file with the library itself, one more
// parser of the person's files outside facts/roster, and the move that ends with the library in
// one place has one more caller to chase.
func TestTomlImports(t *testing.T) {
	var importers []string
	read := 0
	tree := repoTree(t)
	for _, rel := range filesIn(t, goSource) {
		read++
		yes, err := importsToml(rel, tree[rel].Data)
		if yes {
			importers = append(importers, rel)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if read < 100 {
		t.Fatalf("%d Go files read: the walk missed the tree", read)
	}
	for _, f := range tomlFaults(importers, tomlBaseline(t)) {
		t.Error(f)
	}
}

// The ratchet finds a new importer, an importer in the wrong shard and a line nothing
// justifies, and leaves a held importer, and one in facts/roster/read or edit, alone.
func TestTheTomlRatchetFindsWhatMoved(t *testing.T) {
	base := map[string][]string{"config": {"internal/config/load.go", "internal/config/gone.go"}}
	got := tomlFaults([]string{"internal/config/load.go", "internal/kernel/nearest/nearest.go"}, base)
	if len(got) != 2 || !strings.Contains(got[1], "gone.go, which imports no TOML library now") ||
		!strings.Contains(got[0], "internal/kernel/nearest/nearest.go imports a TOML library") {
		t.Errorf("faults %q", got)
	}
	if got := tomlFaults([]string{"internal/config/load.go"}, map[string][]string{"registry": {"internal/config/load.go"}}); len(got) != 1 || !strings.Contains(got[0], "belongs in config.txt") {
		t.Errorf("a wrong shard: %q", got)
	}
	if got := tomlFaults([]string{"internal/facts/roster/read/levels.go", "internal/facts/roster/read/x/y.go"}, nil); len(got) != 1 || !strings.Contains(got[0], "x/y.go imports") {
		t.Errorf("the home needs no line, and a package below it does: %q", got)
	}
	for src, want := range map[string]bool{
		"package x\nimport _ \"github.com/npikall/toml-edit\"\n":                   true,
		"package x\nimport t \"github.com/pelletier/go-toml/v2\"\n":                true,
		"package x\nimport \"github.com/pelletier/go-toml-extra\"\n":               false,
		"package x\n// github.com/pelletier/go-toml in a comment\nimport \"os\"\n": false,
	} {
		if got, err := importsToml("x.go", []byte(src)); err != nil || got != want {
			t.Errorf("%q: %v %v, want %v", src, got, err, want)
		}
	}
}
