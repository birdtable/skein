package words

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/words/contract"
	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// #2486 (G-603): every exported builder of a Finding in this package gives
// one with a Fix. The builders are found in the source, so a new one fails
// here by name until a call of it is listed.
//
// What it costs when this fails: doctor names what is missing and not who
// mends it.
func TestEveryFindingHasFix(t *testing.T) {
	t.Parallel()
	calls := map[string]func() []contract.Finding{
		"Of": func() []contract.Finding {
			var out []contract.Finding
			for _, check := range []string{access.Git, "a runtime's login"} {
				for _, got := range []spec.Tri{spec.No, spec.Unread} {
					f, ok := Of(access.Access{Check: check, Of: "acme", Got: got})
					if !ok {
						t.Fatalf("Of %s %v: no finding", check, got)
					}
					out = append(out, f)
				}
			}
			return out
		},
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range tree.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || !fn.Name.IsExported() || !returnsFinding(fn) {
				continue
			}
			found++
			call := calls[fn.Name.Name]
			if call == nil {
				t.Errorf("%s: %s builds a Finding and no call of it is listed here", file, fn.Name.Name)
				continue
			}
			for _, f := range call() {
				if f.Fix == "" {
					t.Errorf("%s: %s gave %q with no Fix", file, fn.Name.Name, f.Line())
				}
			}
		}
	}
	if found == 0 {
		t.Fatal("the walk found no builder of a Finding")
	}
}

// returnsFinding says whether any result of fn names contract.Finding, alone
// or inside a pointer or a slice.
func returnsFinding(fn *ast.FuncDecl) bool {
	if fn.Type.Results == nil {
		return false
	}
	found := false
	for _, r := range fn.Type.Results.List {
		ast.Inspect(r.Type, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok && s.Sel.Name == "Finding" {
				if pkg, ok := s.X.(*ast.Ident); ok && pkg.Name == "contract" {
					found = true
				}
			}
			return true
		})
	}
	return found
}
