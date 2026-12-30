package hook

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/birdtable/skein/"

// The hook never reaches the network on its own: nothing it
// imports, at any depth inside skein, imports net or net/http, and it never
// imports the notifier. The phase fetch is git's, bounded, and only the
// closed guards and the brief ask for it.
//
// What it costs when this fails: every event of every session waits on a
// network call, and a dead server slows the whole fleet.
func TestTheHookImportsNoNetwork(t *testing.T) {
	seen := map[string]bool{}
	var walk func(pkg string)
	walk = func(pkg string) {
		if seen[pkg] {
			return
		}
		seen[pkg] = true
		dir := filepath.Join("..", strings.TrimPrefix(pkg, module+"internal/"))
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("%s: %v", pkg, err)
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, e.Name()), nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range f.Imports {
				imported, _ := strconv.Unquote(imp.Path.Value)
				switch {
				case imported == "net" || imported == "net/http" || strings.HasPrefix(imported, module+"internal/adapters/notify"):
					t.Errorf("%s/%s imports %s", pkg, e.Name(), imported)
				case strings.HasPrefix(imported, module+"internal/"):
					walk(imported)
				}
			}
		}
	}
	walk(module + "internal/hook")
	if len(seen) < 8 {
		t.Errorf("walked %d packages, so this checked little", len(seen))
	}
}
