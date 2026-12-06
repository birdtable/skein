package repo

// cli/cmd's tests name kernel/spec's launcher types, never package launcher,
// so that package can go. A test file that may still import it
// is a line of testdata/launcher-test-imports/cli-cmd.txt. The layers test
// reads non-test imports only, so this holds the test files.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const launcherTestImports = "testdata/launcher-test-imports/cli-cmd.txt"

// importsLauncher is whether src, the Go file name, imports package launcher
// itself.
func importsLauncher(name string, src []byte) (bool, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(f.Imports, func(i *ast.ImportSpec) bool {
		p, _ := strconv.Unquote(i.Path.Value)
		return strings.HasSuffix(p, "/internal/launcher")
	}), nil
}

// launcherImportFaults is each importer the list does not hold, and each
// line of the list no import makes.
func launcherImportFaults(importers, listed []string) []string {
	var out []string
	for _, f := range importers {
		if !slices.Contains(listed, f) {
			out = append(out, fmt.Sprintf("internal/cli/cmd/%s imports internal/launcher: name kernel/spec's types instead", f))
		}
	}
	for _, f := range listed {
		if !slices.Contains(importers, f) {
			out = append(out, fmt.Sprintf("%s lists %s, which does not import internal/launcher: delete the line", launcherTestImports, f))
		}
	}
	return out
}

// What it costs when this fails: package launcher cannot be deleted while a
// test file still builds against it.
func TestCliCmdTestsImportNoLauncherPackage(t *testing.T) {
	t.Parallel()
	tree := repoTree(t)
	var importers []string
	read := 0
	for _, p := range filesIn(t, func(rel string) bool {
		return path.Dir(rel) == "internal/cli/cmd" && strings.HasSuffix(rel, "_test.go")
	}) {
		read++
		ok, err := importsLauncher(p, tree[p].Data)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			importers = append(importers, path.Base(p))
		}
	}
	if read == 0 {
		t.Fatal("no cli/cmd test file was read")
	}
	b, err := os.ReadFile(launcherTestImports)
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for l := range strings.Lines(string(b)) {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			listed = append(listed, l)
		}
	}
	for _, f := range launcherImportFaults(importers, listed) {
		t.Error(f)
	}
	planted := "package x\n\nimport \"example.com/skein/internal/launcher\"\n"
	if ok, err := importsLauncher("a_test.go", []byte(planted)); !ok || err != nil {
		t.Errorf("a planted import is not found: %v, %v", ok, err)
	}
	if got := launcherImportFaults([]string{"a_test.go"}, []string{"b_test.go"}); len(got) != 2 {
		t.Errorf("an unlisted importer and a stale line: %q", got)
	}
}
