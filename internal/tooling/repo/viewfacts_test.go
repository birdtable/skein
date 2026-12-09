package repo

// The view reads the transcript record and never feeds it: the fleet's
// worker is its one feeder, since a record has one writer. So no file of view/read calls
// PutFacts, and none imports app/factfeed, the feeder, which is the Host's
// capture work (HOST-9) the view may not reach.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const (
	viewReadDir  = "internal/view/read"
	factfeedPath = "internal/app/factfeed"
)

// viewFactsFaults is what the Go file rel does against the rule: each
// import of factfeed and each call of PutFacts, at its line.
func viewFactsFaults(rel string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, 0)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, im := range f.Imports {
		if p, _ := strconv.Unquote(im.Path.Value); strings.HasSuffix(p, "/"+factfeedPath) {
			out = append(out, fmt.Sprintf("%s:%d imports %s: the view reads the record, and the fleet's worker feeds it", rel, fset.Position(im.Pos()).Line, factfeedPath))
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "PutFacts" {
				out = append(out, fmt.Sprintf("%s:%d calls PutFacts: the view puts nothing in the record, which the fleet's worker feeds", rel, fset.Position(c.Pos()).Line))
			}
		}
		return true
	})
	return out, nil
}

// No file of view/read, a test's included, imports factfeed or calls
// PutFacts.
//
// What it costs when this fails: the view feeds the record beside the
// worker, two writers of one file's facts, and the feeder the worker
// should be refused in its place.
func TestTheViewPutsNoFacts(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(root(t), viewReadDir)
	files := 0
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".go" {
			return err
		}
		files++
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root(t), p)
		faults, err := viewFactsFaults(filepath.ToSlash(rel), src)
		for _, f := range faults {
			t.Error(f)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatalf("%s holds no Go file, so this read nothing", viewReadDir)
	}
}

// The rule's selftest: a file that imports factfeed and one that calls
// PutFacts are each a fault at its line, and a FactsHeld call is none.
//
// What it costs when this fails: TestTheViewPutsNoFacts passes a view that
// feeds the record.
func TestTheViewFactsRuleCatchesAFeeder(t *testing.T) {
	t.Parallel()
	src := "package read\n\nimport (\n\t\"context\"\n\n\t\"github.com/birdtable/skein/internal/app/factfeed\"\n)\n\n" +
		"var _ = factfeed.New\n\nfunc f(r interface{ PutFacts(); FactsHeld() }) {\n\tr.FactsHeld()\n\tr.PutFacts()\n\t_ = context.TODO\n}\n"
	got, err := viewFactsFaults("x.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !strings.HasPrefix(got[0], "x.go:6 imports") || !strings.HasPrefix(got[1], "x.go:13 calls PutFacts") {
		t.Errorf("faults %q, want the import at line 6 and the PutFacts call at line 13", got)
	}
}
