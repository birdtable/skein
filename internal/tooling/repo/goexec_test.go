package repo

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// The go commands this package's tests share (X-165). The module is listed and
// the selector built once per run, and a test of the package that runs go list,
// build, run or test itself is refused by TestRepoTestsRunGoOnlyThroughTheSharedHelpers.

// listImports is each package dir names, from go list, and its non-test
// imports, with the module's path.
func listImports(t *testing.T, dir string) (module string, imports map[string][]string) {
	t.Helper()
	out, err := goCommand(".", "list", "-f", "{{.Module.Path}} {{.ImportPath}} {{join .Imports \" \"}}", dir)
	if err != nil {
		t.Fatalf("go list %s: %v", dir, err)
	}
	imports = map[string][]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		module, imports[f[1]] = f[0], f[2:]
	}
	if module == "" || len(imports) == 0 {
		t.Fatalf("go list %s found no package, so this checked nothing", dir)
	}
	return module, imports
}

var (
	listOnce sync.Once
	listJSON []byte
	listErr  string
)

// repoRoot is the module's root, from this package's folder.
var repoRoot = filepath.Join("..", "..", "..")

// goListJSON is go list -json of the module's packages, with what the selector reads, once per run.
func goListJSON(t *testing.T) []byte {
	t.Helper()
	listOnce.Do(func() {
		out, err := goCommand(repoRoot, "list", "-json=ImportPath,Dir,Module,Imports,TestImports,XTestImports,GoFiles,TestGoFiles,XTestGoFiles,IgnoredGoFiles,EmbedFiles,TestEmbedFiles,XTestEmbedFiles", "./...")
		if err != nil {
			listErr = "go list -json: " + err.Error()
			return
		}
		listJSON = out
	})
	if listErr != "" {
		t.Fatal(listErr)
	}
	return listJSON
}

// goCall is one run of go list, build, run or test in a test file.
type goCall struct {
	line int
	sub  string
}

// goCalls is each exec.Command or exec.CommandContext of go in src whose first
// word is list, build, run or test: a literal argument, or the first of an
// append([]string{...}) one.
func goCalls(name, src string) ([]goCall, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		return nil, err
	}
	lit := func(e ast.Expr) string {
		if b, ok := e.(*ast.BasicLit); ok && b.Kind == token.STRING {
			s, _ := strconv.Unquote(b.Value)
			return s
		}
		return ""
	}
	var out []goCall
	ast.Inspect(f, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Command" && sel.Sel.Name != "CommandContext" {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); !ok || id.Name != "exec" {
			return true
		}
		args := c.Args
		if sel.Sel.Name == "CommandContext" && len(args) > 0 {
			args = args[1:]
		}
		if len(args) < 2 || lit(args[0]) != "go" {
			return true
		}
		sub := lit(args[1])
		if a, ok := args[1].(*ast.CallExpr); ok && len(a.Args) > 0 { // append([]string{"test", ...}, ...)
			if cl, ok := a.Args[0].(*ast.CompositeLit); ok && len(cl.Elts) > 0 {
				sub = lit(cl.Elts[0])
			}
		}
		if slices.Contains([]string{"list", "build", "run", "test"}, sub) {
			out = append(out, goCall{fset.Position(c.Pos()).Line, sub})
		}
		return true
	})
	return out, nil
}

// X-165: the go commands of this package's tests run through goexec_test.go
// and golist_test.go, once per run. The calls outside them are a baseline that
// only shrinks.
//
// What it costs when this fails: each test that lists or builds the module
// itself pays for it again, and the package's wall was 40 to 58 s of those.
func TestRepoTestsRunGoOnlyThroughTheSharedHelpers(t *testing.T) {
	shared := []string{"goexec_test.go", "golist_test.go"}
	held := map[string]int{}
	b, err := os.ReadFile(filepath.Join("testdata", "goexec-baseline.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			held[l]++
		}
	}
	tree := repoTree(t)
	for _, p := range filesIn(t, func(rel string) bool {
		return filepath.Dir(rel) == "internal/tooling/repo" && strings.HasSuffix(rel, "_test.go")
	}) {
		name := filepath.Base(p)
		if slices.Contains(shared, name) {
			continue
		}
		calls, err := goCalls(p, string(tree[p].Data))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range calls {
			key := name + " go " + c.sub
			if held[key] > 0 {
				held[key]--
				continue
			}
			t.Errorf("%s:%d runs go %s itself: use goImports, listImports or goListJSON, or add the call to the baseline with its reason (it only shrinks)", p, c.line, c.sub)
		}
	}
	for k, n := range held {
		for range n {
			t.Errorf("testdata/goexec-baseline.txt holds %q, which no test makes now: delete the line, the baseline only shrinks", k)
		}
	}
}

// The rule above, against planted source: each call found by its line, the
// shared forms and other programs left alone.
func TestTheGoCallRatchetFindsAPlantedCall(t *testing.T) {
	src := `package repo

import "os/exec"

func f() {
	exec.Command("go", "list", "./...")
	exec.Command("go", append([]string{"test", "-count=1"}, "x")...)
	exec.CommandContext(nil, "go", "build", "-o", "x")
	exec.Command("go", "vet", "./...")
	exec.Command("make", "list")
}
`
	got, err := goCalls("x_test.go", src)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got) != "[{6 list} {7 test} {8 build}]" {
		t.Errorf("found %v, want go list at 6, go test at 7, go build at 8", got)
	}
}
