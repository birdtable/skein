package repo

// Only the acceptance suite runs the
// binary. clitest builds it, and a package that imports clitest is re-run by
// task select for every change the binary reaches, so each importer outside
// internal/tooling/acceptance costs a run of its tests per change. The
// importers that remain start in testdata/clitest-importers/<package>.txt,
// a line per importing file, "<file> <reason>", the reason led by the row
// that ends it where a row does, and the files only shrink.

import (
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

const (
	clitestImporters = "testdata/clitest-importers"
	clitestPath      = "internal/tooling/clitest"
)

// clitestImporter is whether src, the Go file rel, imports clitest.
func clitestImporter(rel string, src []byte) (bool, error) {
	f, err := parser.ParseFile(token.NewFileSet(), rel, src, parser.ImportsOnly)
	if err != nil {
		return false, err
	}
	for _, im := range f.Imports {
		if p, _ := strconv.Unquote(im.Path.Value); strings.HasSuffix(p, "/"+clitestPath) { //nolint:errcheck // a parsed import's path is quoted
			return true, nil
		}
	}
	return false, nil
}

// clitestFaults is what importers, package directory to the files that import
// clitest, break against baseline, package directory to its lines: an
// importer the baseline does not hold, by file, and a baseline line whose
// file no longer imports it, which is to go.
func clitestFaults(importers map[string][]string, baseline map[string][]string) []string {
	var out []string
	dirs := map[string]bool{}
	for d := range importers {
		dirs[d] = true
	}
	for d := range baseline {
		dirs[d] = true
	}
	for d := range dirs {
		held := map[string]string{}
		for _, l := range baseline[d] {
			file, _, _ := strings.Cut(l, " ")
			held[file] = l
		}
		for _, file := range importers[d] {
			if _, ok := held[file]; !ok {
				out = append(out, fmt.Sprintf("%s imports clitest (%s): only the acceptance suite runs the binary, so use tooling/isolate, or a fake the test is handed (testing target rule 15)", d, file))
				continue
			}
			delete(held, file)
		}
		for _, l := range held {
			out = append(out, fmt.Sprintf("%s/%s holds %q, but %s no longer imports clitest: delete the line, the baseline only shrinks", clitestImporters, shardName(d), l, d))
		}
	}
	slices.Sort(out)
	return out
}

// readClitestBaseline is every line of dir's shards by the package each
// names, and what is wrong with the folder or a line without its reason.
func readClitestBaseline(dir string) (map[string][]string, []string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, []string{err.Error()}
	}
	out := map[string][]string{}
	var faults []string
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(dir, e.Name())) //nolint:gosec // a tracked file of the repo
		if err != nil || e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
			faults = append(faults, fmt.Sprintf("%s/%s is no shard: one <package directory>.txt per package", dir, e.Name()))
			continue
		}
		pkg := ""
		for _, l := range strings.Split(string(b), "\n") {
			l = strings.TrimSpace(l)
			switch {
			case strings.HasPrefix(l, "# package "):
				pkg = strings.TrimPrefix(l, "# package ")
			case l != "" && !strings.HasPrefix(l, "#"):
				if file, reason, _ := strings.Cut(l, " "); !strings.HasSuffix(file, ".go") || strings.TrimSpace(reason) == "" {
					faults = append(faults, fmt.Sprintf("%s/%s: %q is no \"<file>.go <reason>\" line", dir, e.Name(), l))
				}
				out[pkg] = append(out[pkg], l)
			}
		}
		if pkg == "" || shardName(pkg) != e.Name() {
			faults = append(faults, fmt.Sprintf("%s/%s names no package of its name in a \"# package <directory>\" line", dir, e.Name()))
		}
	}
	return out, faults
}

// What it costs when this fails: a package that builds the binary in its
// tests is re-run for every change the binary reaches, so the push waits on
// tests that prove nothing the acceptance suite does not.
func TestOnlyTheAcceptanceSuiteRunsTheBinary(t *testing.T) {
	tree := repoTree(t)
	importers := map[string][]string{}
	for _, p := range filesIn(t, func(rel string) bool {
		return strings.HasSuffix(rel, ".go") && !strings.Contains(rel, "/testdata/")
	}) {
		dir := path.Dir(p)
		if dir == clitestPath || dir == "internal/tooling/acceptance" || strings.HasPrefix(dir, "internal/tooling/acceptance/") {
			continue
		}
		if ok, err := clitestImporter(p, tree[p].Data); err != nil {
			t.Fatal(err)
		} else if ok {
			importers[dir] = append(importers[dir], path.Base(p))
		}
	}
	if len(importers) == 0 {
		t.Fatal("no package outside the acceptance suite imports clitest, so this read nothing: if that is so, delete the baseline and this guard")
	}
	baseline, faults := readClitestBaseline(clitestImporters)
	for _, f := range slices.Concat(faults, clitestFaults(importers, baseline)) {
		t.Error(f)
	}
}

// The rule against planted sources: clitest found by its import and not by a
// string that names it, a new importer named by package and file, and a
// baseline line whose file no longer imports it.
func TestClitestImportIsFoundAndTheBaselineOnlyShrinks(t *testing.T) {
	yes := "package x\n\nimport \"example.com/skein/internal/tooling/clitest\"\n\nvar _ = clitest.Run\n"
	no := "package x\n\nvar _ = \"internal/tooling/clitest\"\n"
	if ok, _ := clitestImporter("a_test.go", []byte(yes)); !ok {
		t.Error("an import of clitest is not found")
	}
	if ok, _ := clitestImporter("a_test.go", []byte(no)); ok {
		t.Error("a string that names clitest is taken for an import")
	}
	got := clitestFaults(
		map[string][]string{"internal/domain/gate": {"main_test.go"}, "internal/cli/cmd": {"main_test.go"}},
		map[string][]string{"internal/cli/cmd": {"main_test.go FakeClaude"}, "internal/adapters/proc": {"main_test.go Isolate"}})
	want := []string{
		`internal/domain/gate imports clitest (main_test.go): only the acceptance suite runs the binary, so use tooling/isolate, or a fake the test is handed (testing target rule 15)`,
		`testdata/clitest-importers/adapters-proc.txt holds "main_test.go Isolate", but internal/adapters/proc no longer imports clitest: delete the line, the baseline only shrinks`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
