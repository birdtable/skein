package repo

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A writeScan finds the calls that write a file one of names stands for, or a
// string literal says, in its path or through a variable assigned from one
// in the same function. It reads a call by its package and name: a path handed
// to a helper that writes it is seen only where the helper is one of calls.
type writeScan struct {
	names   []string
	literal func(string) bool
	calls   map[string][]string
}

// writeCalls are the calls that write or move a file, by package, go-files'
// and the os package's, with more beside them.
func writeCalls(more map[string][]string) map[string][]string {
	calls := map[string][]string{
		"write": {"File", "FileIn", "Append"}, "os": {"WriteFile", "Rename", "Create"}, "starterfile": {"WriteNew"},
	}
	maps.Copy(calls, more)
	return calls
}

// pathArgs is how many of a write call's first arguments say where it writes; what is
// written comes after them, and may well speak of the file.
func pathArgs(call string) int {
	switch call {
	case "Rename", "FileIn": // from and to; a folder and a name in it
		return 2
	case "Append": // a context, a folder and a name in it
		return 3
	}
	return 1
}

// named is whether e names the file, or a variable in tainted.
func (s writeScan) named(e ast.Node, tainted map[string]bool) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.KeyValueExpr: // a field's name in a literal is no path, and its value may be
			found = found || s.named(x.Value, tainted)
			return false
		case *ast.Ident:
			found = found || slices.Contains(s.names, x.Name) || tainted[x.Name]
		case *ast.BasicLit:
			if text, err := strconv.Unquote(x.Value); err == nil && x.Kind == token.STRING {
				found = found || s.literal(text)
			}
		}
		return !found
	})
	return found
}

// taint is the identifiers a function assigns from the file's path, to a fixed point.
func (s writeScan) taint(body ast.Node) map[string]bool {
	tainted := map[string]bool{}
	for range 3 {
		ast.Inspect(body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				s.assigned(x.Lhs, x.Rhs, tainted)
			case *ast.ValueSpec:
				names := make([]ast.Expr, len(x.Names))
				for i, id := range x.Names {
					names[i] = id
				}
				s.assigned(names, x.Values, tainted)
			}
			return true
		})
	}
	return tainted
}

// assigned marks the identifiers on the left as tainted when anything on the right names the
// file's path.
func (s writeScan) assigned(lhs, rhs []ast.Expr, tainted map[string]bool) {
	for _, r := range rhs {
		if !s.named(r, tainted) {
			continue
		}
		for _, l := range lhs {
			if id, ok := l.(*ast.Ident); ok && id.Name != "err" {
				tainted[id.Name] = true
			}
		}
	}
}

// file is the places in src (as name:line) where a write call's path is the file's. A package imported under another name is read by its own.
func (s writeScan) file(name string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	aliases := map[string]string{}
	for _, i := range f.Imports {
		if p, err := strconv.Unquote(i.Path.Value); err == nil && i.Name != nil {
			aliases[i.Name.Name] = path.Base(p)
		}
	}
	var out []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		tainted := s.taint(fn.Body)
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := c.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			x, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			pkg := x.Name
			if own, ok := aliases[pkg]; ok {
				pkg = own
			}
			if !slices.Contains(s.calls[pkg], sel.Sel.Name) {
				return true
			}
			paths := c.Args[:min(pathArgs(sel.Sel.Name), len(c.Args))]
			if slices.ContainsFunc(paths, func(a ast.Expr) bool { return s.named(a, tainted) }) {
				out = append(out, fmt.Sprintf("%s:%d: %s.%s", name, fset.Position(c.Pos()).Line, pkg, sel.Sel.Name))
			}
			return true
		})
	}
	return out, nil
}

// tree is what file finds in the Go that ships, the folders in but left out.
func (s writeScan) tree(t *testing.T, but ...string) []string {
	t.Helper()
	var hits []string
	read := 0
	tree := repoTree(t)
	for _, rel := range filesIn(t, func(rel string) bool {
		return goSource(rel) && !slices.ContainsFunc(but, func(dir string) bool { return strings.HasPrefix(rel, dir) })
	}) {
		read++
		w, err := s.file(rel, tree[rel].Data)
		if err != nil {
			t.Fatal(err)
		}
		hits = append(hits, w...)
	}
	if read < 100 {
		t.Fatalf("%d Go files read: the walk missed the tree", read)
	}
	return hits
}
