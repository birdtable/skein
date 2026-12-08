package repo

// The client, the skein command and the surfaces it draws, talks to the
// engine through its socket and imports none of its packages. The imports it
// still makes are the lines of testdata/client-engine-imports/list.txt: a new
// one fails, and so does a line no import makes any more, so the list only
// shrinks. Test files are not read: they build only under go test.

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const clientEngineImports = "testdata/client-engine-imports/list.txt"

// clientRoots are the folders whose packages are the client's.
func clientRoots() []string {
	return []string{"cmd/skein", "internal/cli", "internal/hook", "internal/surfaces/cli", "internal/surfaces/tui"}
}

// isClientFile is whether rel, a tracked file, is a non-test Go file of a
// client package.
func isClientFile(rel string) bool {
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "/testdata/") {
		return false
	}
	return slices.ContainsFunc(clientRoots(), func(r string) bool {
		return rel == r || strings.HasPrefix(rel, r+"/")
	})
}

// engineImports is each package under internal/engine that src, the Go file
// name, imports, as a path from the module's root.
func engineImports(name string, src []byte) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, i := range f.Imports {
		p, _ := strconv.Unquote(i.Path.Value)
		if _, rest, ok := strings.Cut(p, "/internal/engine/"); ok {
			out = append(out, "internal/engine/"+rest)
		}
	}
	return out, nil
}

// clientImportFaults is each import the list does not hold, and each line of
// the list no import makes.
func clientImportFaults(imports, listed []string) []string {
	var out []string
	for _, l := range imports {
		if !slices.Contains(listed, l) {
			pkg, dep, _ := strings.Cut(l, " ")
			out = append(out, fmt.Sprintf("%s imports %s: the client reaches the engine through its socket, not its packages", pkg, dep))
		}
	}
	for _, l := range listed {
		if !slices.Contains(imports, l) {
			out = append(out, fmt.Sprintf("%s lists %q, which no file imports any more: delete the line", clientEngineImports, l))
		}
	}
	return out
}

// What it costs when this fails: the client and the engine cannot ship or
// change apart while the client builds against the engine's packages.
func TestClientImportsOfTheEngineOnlyShrink(t *testing.T) {
	t.Parallel()
	tree := repoTree(t)
	var imports []string
	read := 0
	for _, p := range filesIn(t, isClientFile) {
		read++
		deps, err := engineImports(p, tree[p].Data)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range deps {
			if l := path.Dir(p) + " " + d; !slices.Contains(imports, l) {
				imports = append(imports, l)
			}
		}
	}
	if read == 0 {
		t.Fatal("no client file was read")
	}
	b, err := os.ReadFile(clientEngineImports)
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for l := range strings.Lines(string(b)) {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			listed = append(listed, l)
		}
	}
	for _, f := range clientImportFaults(imports, listed) {
		t.Error(f)
	}
	planted := "package x\n\nimport \"example.com/skein/internal/engine/host/door\"\n"
	if got, err := engineImports("a.go", []byte(planted)); err != nil || !slices.Equal(got, []string{"internal/engine/host/door"}) {
		t.Errorf("a planted import is not found: %q, %v", got, err)
	}
	if got := clientImportFaults([]string{"cmd/skein internal/engine/a"}, []string{"cmd/skein internal/engine/b"}); len(got) != 2 {
		t.Errorf("an unlisted import and a stale line: %q", got)
	}
	for rel, want := range map[string]bool{"cmd/skein/main.go": true, "internal/cli/cmd/up_test.go": false, "internal/hookx/a.go": false, "internal/surfaces/view/a.go": false} {
		if got := isClientFile(rel); got != want {
			t.Errorf("isClientFile(%q) = %v, want %v", rel, got, want)
		}
	}
}
