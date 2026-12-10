package repo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// helpBarred are words a command's help may not hold: make has had no
// Makefile since v0.3.0, and E2E is a fleet's seat name, not a word of
// skein's a person running it knows. v0.4.0's help said both, in proven's
// and report's lines.
func helpBarred() []string { return []string{"make ", "E2E"} }

// helpSources are the files that write a command's help: the command tree,
// and the menu's one line per command.
func helpSources(t *testing.T, top string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(top, "internal", "surfaces", "cli", "root", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		if !strings.HasSuffix(f, "_test.go") {
			out = append(out, f)
		}
	}
	return append(out, filepath.Join(top, "internal", "cli", "cmd", "menu.go"))
}

// helpLiterals are the strings of src that a person reads as help: a
// command's Short, Long and Example, set in its literal or after it, a flag's
// usage line, and a menu row's blurb, each with where it is.
func helpLiterals(t *testing.T, fset *token.FileSet, src string) map[string]string {
	t.Helper()
	f, err := parser.ParseFile(fset, src, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	keep := func(e ast.Expr) {
		ast.Inspect(e, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if s, err := strconv.Unquote(lit.Value); err == nil {
					out[fset.Position(lit.Pos()).String()] = s
				}
			}
			return true
		})
	}
	help := func(name string) bool {
		return name == "Short" || name == "Long" || name == "Example" || name == "blurb"
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.KeyValueExpr:
			if k, ok := n.Key.(*ast.Ident); ok && help(k.Name) {
				keep(n.Value)
			}
		case *ast.AssignStmt:
			for i, l := range n.Lhs {
				if s, ok := l.(*ast.SelectorExpr); ok && help(s.Sel.Name) && i < len(n.Rhs) {
					keep(n.Rhs[i])
				}
			}
		case *ast.CallExpr:
			if flagCall(n) && len(n.Args) > 0 {
				keep(n.Args[len(n.Args)-1])
			}
		}
		return true
	})
	return out
}

// flagCall is a call on a command's flag set, c.Flags().StringVar(...): its
// last argument is the flag's usage line.
func flagCall(c *ast.CallExpr) bool {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	inner, ok := sel.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	set, ok := inner.Fun.(*ast.SelectorExpr)
	return ok && (set.Sel.Name == "Flags" || set.Sel.Name == "PersistentFlags")
}

// No command's help says make or E2E: the help says what a command does in
// the words of the person running it, and neither is one of them.
//
// What it costs when this fails: skein --help names a build tool skein no
// longer has, or a fleet's seat, and a person reads it as a step of theirs.
func TestNoHelpTextSaysMakeOrE2E(t *testing.T) {
	t.Parallel()
	top := root(t)
	fset := token.NewFileSet()
	seen := 0
	for _, src := range helpSources(t, top) {
		for at, s := range helpLiterals(t, fset, src) {
			seen++
			for _, w := range helpBarred() {
				if strings.Contains(s, w) {
					rel, _ := filepath.Rel(top, at)
					t.Errorf("%s: help says %q: say what the command does in its user's words", rel, w)
				}
			}
		}
	}
	if seen < 100 {
		t.Fatalf("read %d help strings, too few to be the command tree's: the reader has lost its way", seen)
	}
}
