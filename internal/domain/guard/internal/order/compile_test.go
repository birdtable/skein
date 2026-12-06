package order

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A guard put in another slot's place does not compile. The
// fixture puts a guard of the ask slot in the protected-paths field, and the
// build must refuse it for that reason, naming the slot method the guard
// lacks; the same fixture with the guard in its own slot builds, so the
// refusal is the slot's and not a typo's. The type check is go/types', the
// order package read from its source: nothing is built or written.
//
// What it costs when this fails: a slot takes any guard, and a guard meant to
// run fourth runs first, unseen until a call it should have asked about is
// refused, or one it should have refused is asked.
func TestAWrongSlotDoesNotCompile(t *testing.T) {
	dir, err := filepath.Abs(filepath.Join("testdata", "wrongslot"))
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(dir, "main.go.txt")) //nolint:gosec // the package's own fixture
	if err != nil {
		t.Fatal(err)
	}
	build := func(s string) (string, bool) {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filepath.Join(dir, "main.go"), s, 0)
		if err != nil {
			t.Fatal(err)
		}
		var errs []string
		conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil), Error: func(err error) { errs = append(errs, err.Error()) }}
		_, _ = conf.Check("main", fset, []*ast.File{f}, nil)
		return strings.Join(errs, "\n"), len(errs) == 0
	}
	out, ok := build(string(src))
	if ok {
		t.Fatal("a guard of the ask slot in the protected-paths slot built")
	}
	if !strings.Contains(out, "ProtectedPathsSlot") {
		t.Errorf("the build refused the fixture, but not for the slot:\n%s", out)
	}
	right := strings.Replace(string(src), "ProtectedPaths: ask{}", "Ask: ask{}", 1)
	if right == string(src) {
		t.Fatal("the fixture has no guard in the protected-paths slot to move")
	}
	if out, ok := build(right); !ok {
		t.Errorf("the same guard in its own slot did not build:\n%s", out)
	}
}
