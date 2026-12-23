package repo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strings"
	"testing"
)

// loaderPkg is the one package that makes a roster, a config tree or a machine from its file.
const loaderPkg = "internal/app/rostertree"

// loads are the calls that make one, by package.
var loads = map[string][]string{ //nolint:gochecknoglobals // the test's table, read only
	"internal/domain/roster":    {"Build", "BuildMachine", "BuildTree"},
	"internal/kernel/spec":      {"WiredConfigFiles"},
	"internal/kernel/tomllines": {"Doc"},
	readPkg:                     {"File", "Machine", "ProjectFiles"},
}

// loadsIn are the calls of loads in src, the code at rel, each with its line.
func loadsIn(rel string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	imports := importNames(f)
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		pkg := strings.TrimPrefix(imports[x.Name], skeinModule)
		if slices.Contains(loads[pkg], sel.Sel.Name) {
			out = append(out, fset.Position(sel.Pos()).String()+": "+path.Base(pkg)+"."+sel.Sel.Name)
		}
		return true
	})
	return out, nil
}

// skein.toml, the files beside it and machine.toml are made into the roster, the tree and the
// machine in one place, app/rostertree; every command, hook and round takes them from it.
//
// What it costs when this fails: a command loads a roster its own way, with its own error text and
// without a check or a file the others read, and skein says two things of one roster.
func TestOnlyRostertreeLoadsTheConfigFiles(t *testing.T) {
	t.Parallel()
	own := 0
	for rel, src := range goCode(t) {
		if path.Dir(rel) == readPkg || strings.HasPrefix(rel, "internal/tooling/") {
			continue // the reader itself, which makes the Doc rostertree takes
		}
		hits, err := loadsIn(rel, src)
		if err != nil {
			t.Fatal(err)
		}
		if path.Dir(rel) == loaderPkg {
			own += len(hits)
			continue
		}
		for _, h := range hits {
			t.Errorf("%s: load it through %s", h, loaderPkg)
		}
	}
	if own == 0 {
		t.Errorf("%s loads nothing by the calls this test knows, so it checked nothing", loaderPkg)
	}
}

// A load is found under an import's own name and under another, and as a value.
func TestTheLoaderScanFindsALoad(t *testing.T) {
	t.Parallel()
	got, err := loadsIn("x.go", []byte(`package x

import (
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

func a() { _, _ = domainroster.BuildMachine(spec.Doc{}) }

var b = spec.WiredConfigFiles

func c() { plan.Build() }
`))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"x.go:9:19: roster.BuildMachine", "x.go:11:9: spec.WiredConfigFiles"}; !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
}
