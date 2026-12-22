package words

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A source is one of skein's non-test Go files: its folder, its package and
// its syntax.
type source struct {
	dir, pkg string
	file     *ast.File
}

// productSources are the non-test Go files under internal, less the test
// support: internal/tooling and a port's contract package.
func productSources(t *testing.T) (*token.FileSet, []source) {
	t.Helper()
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	var out []source
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == "tooling" || n == "contract" || n == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		out = append(out, source{filepath.Dir(path), f.Name.Name, f})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return fset, out
}

// constants are the string constants of each folder, by folder and name. An
// alias of another package's constant (ledger.Sent is spec.LedgerSent) is
// followed, by that package's name.
func constants(t *testing.T, srcs []source) (byDir, byPkg map[string]map[string]string) {
	t.Helper()
	byDir, byPkg = map[string]map[string]string{}, map[string]map[string]string{}
	// Two passes, so an alias finds its target whatever the walk's order.
	for range 2 {
		for _, s := range srcs {
			if byDir[s.dir] == nil {
				byDir[s.dir] = map[string]string{}
			}
			if byPkg[s.pkg] == nil {
				byPkg[s.pkg] = map[string]string{}
			}
			for _, d := range s.file.Decls {
				g, ok := d.(*ast.GenDecl)
				if !ok || g.Tok != token.CONST {
					continue
				}
				for _, sp := range g.Specs {
					v := sp.(*ast.ValueSpec)
					for i, n := range v.Names {
						if i >= len(v.Values) {
							continue
						}
						if word, ok := word(t, v.Values[i], byDir[s.dir], byPkg); ok {
							byDir[s.dir][n.Name], byPkg[s.pkg][n.Name] = word, word
						}
					}
				}
			}
		}
	}
	return byDir, byPkg
}

// word is e as a string known from the source: a literal, a constant of the
// same folder or one of another package. A variable or a field is not.
func word(t *testing.T, e ast.Expr, local map[string]string, byPkg map[string]map[string]string) (string, bool) {
	t.Helper()
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(x.Value)
		if err != nil {
			t.Fatal(err)
		}
		return s, true
	case *ast.Ident:
		s, ok := local[x.Name]
		return s, ok
	case *ast.SelectorExpr:
		p, ok := x.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		s, ok := byPkg[p.Name][x.Sel.Name]
		return s, ok
	}
	return "", false
}

// isLedgerLine is whether typ, in package pkg, is one of the three shapes a
// ledger line is written as.
func isLedgerLine(typ ast.Expr, pkg string) bool {
	name := ""
	switch x := typ.(type) {
	case *ast.Ident:
		name = pkg + "." + x.Name
	case *ast.SelectorExpr:
		if p, ok := x.X.(*ast.Ident); ok {
			name = p.Name + "." + x.Sel.Name
		}
	}
	return name == "ledger.Line" || name == "spec.LedgerLine" || name == "spec.LedgerEntry"
}

// Every action word the product writes on a ledger line passes KindOK: each
// ledger.Line, spec.LedgerLine and spec.LedgerEntry in skein's source whose
// Action the source says, whichever package declares the word. An Action
// held in a variable is not read here: the lines of plan.Deps.held, of
// cmd's logStopExit and of the caller that picks its word from a slice.
//
// What it costs when this fails: the writer refuses the line by name and it
// is lost. A lost hook-notice line has a lead told of the same hook again at
// every start. A line the store puts on the chain itself is not refused
// there, and a verifier that reads the list refuses it.
func TestEveryWrittenActionPassesKindOK(t *testing.T) {
	t.Parallel()
	fset, srcs := productSources(t)
	byDir, byPkg := constants(t, srcs)
	seen := map[string]bool{}
	// The words of lines that are told to a caller and never written.
	toldOnly := map[string]bool{"nudged": true} // enginecmd.Nudged
	for _, s := range srcs {
		ast.Inspect(s.file, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok || !isLedgerLine(lit.Type, s.pkg) {
				return true
			}
			for _, el := range lit.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				if k, ok := kv.Key.(*ast.Ident); !ok || k.Name != "Action" {
					continue
				}
				w, ok := word(t, kv.Value, byDir[s.dir], byPkg)
				if !ok {
					continue
				}
				seen[w] = true
				if !toldOnly[w] && !KindOK(w) {
					t.Errorf("%s writes %q, which KindOK refuses", fset.Position(kv.Pos()), w)
				}
			}
			return true
		})
	}
	// One of each way a word is written, so a walk that reads nothing fails.
	for _, w := range []string{"hook-notice", "sent", "orchestrator", "given", "gap"} {
		if !seen[w] {
			t.Errorf("the walk found no line that writes %q", w)
		}
	}
}
