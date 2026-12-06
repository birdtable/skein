package api_test

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"

	api "github.com/birdtable/skein/internal/app/query/shape"
)

// routesGolden is every route the contract names, as the server matches it,
// for a reader outside Go: page-tests holds the page's requests to it.
const routesGolden = "testdata/golden/routes.json"

// namedRoute is one route constant: its name in api.go and its path.
type namedRoute struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// routeConsts reads every Route constant from api.go, in its order, each
// path worked out as the compiler would: a string, another constant of the
// file, or a sum of them.
func routeConsts(t *testing.T) []namedRoute {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "api.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	exprs := map[string]ast.Expr{}
	var order []string
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, s := range g.Specs {
			v := s.(*ast.ValueSpec) //nolint:forcetypeassert // a const spec is a value spec
			for i, n := range v.Names {
				if i < len(v.Values) {
					exprs[n.Name] = v.Values[i]
					order = append(order, n.Name)
				}
			}
		}
	}
	var eval func(e ast.Expr) string
	eval = func(e ast.Expr) string {
		switch x := e.(type) {
		case *ast.BasicLit:
			if s, err := strconv.Unquote(x.Value); err == nil && x.Kind == token.STRING {
				return s
			}
		case *ast.Ident:
			if v, ok := exprs[x.Name]; ok {
				return eval(v)
			}
		case *ast.BinaryExpr:
			if x.Op == token.ADD {
				return eval(x.X) + eval(x.Y)
			}
		case *ast.ParenExpr:
			return eval(x.X)
		}
		t.Fatalf("api.go: a route's path this test cannot work out: %T", e)
		return ""
	}
	var out []namedRoute
	for _, n := range order {
		if strings.HasPrefix(n, "Route") {
			out = append(out, namedRoute{n, eval(exprs[n])})
		}
	}
	return out
}

// Every route of the contract is in testdata/golden/routes.json, as the
// server matches it, so a reader outside Go reads the routes the Go side
// declares rather than parsing api.go. SKEIN_GOLDEN=write (make goldens)
// writes it again.
//
// What it costs when this fails: page-tests holds the page to routes the
// server no longer serves, and refuses the ones it does.
func TestTheRoutesAreTheirGoldenFile(t *testing.T) {
	t.Parallel()
	got := routeConsts(t)
	byName := map[string]string{}
	for _, r := range got {
		byName[r.Name] = r.Path
	}
	// the reading of api.go agrees with the compiler's, for a route under
	// Prefix and one outside it
	if byName["RouteSnapshot"] != api.RouteSnapshot || byName["RouteHealth"] != api.RouteHealth || len(got) < 10 {
		t.Fatalf("api.go read as %v", got)
	}
	b, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(routesGolden, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(routesGolden)
	if err != nil || !bytes.Equal(b, want) {
		t.Errorf("%s is not the routes api.go names now: run make goldens and read the diff", routesGolden)
	}
}
