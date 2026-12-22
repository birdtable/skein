package repo

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// acceptanceSuite is the folder of the cases that run the real binary.
const acceptanceSuite = "internal/tooling/acceptance/"

// loopPackages are the packages that make a fleet's rounds or apply a plan,
// under skein's module, each with the packages below it: what the Engine
// runs for a fleet, and no acceptance case calls. internal/app/apply is
// where the one apply path goes, named before it is there.
var loopPackages = []string{ //nolint:gochecknoglobals // the table the test reads
	"internal/app/apply",
	"internal/cli/cmd",
	"internal/engine/host/worker",
	"internal/engine/orchestrator/loop",
	"internal/plan",
	"internal/watch",
}

// loopLeft are the acceptance files that import one of loopPackages, each
// with why it runs no fleet through it.
var loopLeft = map[string]string{ //nolint:gochecknoglobals // the table the test reads
	"internal/tooling/acceptance/budgetrun_test.go":     "reads a plan's digest, which the park it measures carries: a measurement, not a journey",
	"internal/tooling/acceptance/detect_crash_test.go":  "makes a plan in memory from an unread boot time, which nothing outside the binary can bring about; its journey runs skein's commands",
	"internal/tooling/acceptance/detect_resume_test.go": "hands the detector a context it could not read, which no plan's words show; its journey runs skein's commands",
}

// Every acceptance case that runs a fleet runs it as a person does: skein's
// commands, and the Engine's worker behind them. None imports the packages
// that make a round or apply a plan, and none runs the worker's command
// itself.
//
// What it costs when this fails: a case passes on a path no person takes,
// a worker run by hand beside the Engine's own, and the path a person does
// take breaks with the suite green.
func TestAcceptanceRunsAFleetThroughTheEngine(t *testing.T) {
	t.Parallel()
	tree := repoTree(t)
	files := filesIn(t, func(rel string) bool {
		return strings.HasPrefix(rel, acceptanceSuite) && strings.HasSuffix(rel, ".go")
	})
	if len(files) == 0 {
		t.Fatalf("no Go file is under %s: the suite moved, and this test reads nothing", acceptanceSuite)
	}
	left := map[string]bool{}
	for _, rel := range files {
		imports, runs := besideTheEngine(t, rel, tree[rel].Data)
		if why, ok := loopLeft[rel]; ok && len(imports) > 0 {
			left[rel] = true
			if why == "" {
				t.Errorf("%s: its row in loopLeft says no reason", rel)
			}
			imports = nil
		}
		for _, found := range slices.Concat(imports, runs) {
			t.Errorf("%s: drive the fleet with skein's commands through the Engine (keptByTheEngine)", found)
		}
	}
	for rel := range loopLeft {
		if !left[rel] {
			t.Errorf("loopLeft names %s, which imports none of the loop's packages: take its row out", rel)
		}
	}
}

// The judge against planted files: each way round the Engine is found, by
// its line, and a case that uses skein's commands is not.
func TestAWayRoundTheEngineIsFound(t *testing.T) {
	t.Parallel()
	const head = "package acceptance\n"
	for name, c := range map[string]struct {
		src  string
		want []string
	}{
		"the worker's package": {head + `import _ "github.com/birdtable/skein/internal/engine/host/worker"`, []string{"a_test.go:2 imports internal/engine/host/worker"}},
		"below the loop":       {head + `import _ "github.com/birdtable/skein/internal/engine/orchestrator/loop/x"`, []string{"a_test.go:2 imports internal/engine/orchestrator/loop/x"}},
		"the apply path":       {head + `import _ "github.com/birdtable/skein/internal/app/apply"`, []string{"a_test.go:2 imports internal/app/apply"}},
		"a worker by hand":     {head + "var _ = start(t, dir, env,\n\t\"engine\", \"worker\", \"--apply\")", []string{"a_test.go:3 runs engine worker"}},
		"a worker's arguments": {head + `var _ = []string{"engine", "worker"}`, []string{"a_test.go:2 runs engine worker"}},
		"a name alike":         {head + `import _ "github.com/birdtable/skein/internal/planner"`, nil},
		"skein's commands":     {head + `var _ = run("up", "--apply", "--watch") + run("engine", "start", "--apply")`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			imports, runs := besideTheEngine(t, "a_test.go", []byte(c.src))
			if got := slices.Concat(imports, runs); !slices.Equal(got, c.want) {
				t.Errorf("found %q, want %q", got, c.want)
			}
		})
	}
}

// besideTheEngine is where src, the Go file at path, goes round the Engine:
// each import of a loop package, and each list of arguments that runs the
// worker's command.
func besideTheEngine(t *testing.T, path string, src []byte) (imports, runs []string) {
	t.Helper()
	set := token.NewFileSet()
	f, err := parser.ParseFile(set, path, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	at := func(p token.Pos) string { return fmt.Sprintf("%s:%d", path, set.Position(p).Line) }
	for _, i := range f.Imports {
		name, _ := strconv.Unquote(i.Path.Value)
		pkg, ours := strings.CutPrefix(name, "github.com/birdtable/skein/")
		if ours && slices.ContainsFunc(loopPackages, func(p string) bool { return pkg == p || strings.HasPrefix(pkg, p+"/") }) {
			imports = append(imports, at(i.Pos())+" imports "+pkg)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		var args []ast.Expr
		switch x := n.(type) {
		case *ast.CallExpr:
			args = x.Args
		case *ast.CompositeLit:
			args = x.Elts
		}
		for i := 1; i < len(args); i++ {
			if text(args[i-1]) == "engine" && text(args[i]) == "worker" {
				runs = append(runs, at(args[i].Pos())+" runs engine worker")
			}
		}
		return true
	})
	return imports, runs
}

// text is e's value where it is a string literal, "" otherwise.
func text(e ast.Expr) string {
	l, ok := e.(*ast.BasicLit)
	if !ok || l.Kind != token.STRING {
		return ""
	}
	v, _ := strconv.Unquote(l.Value)
	return v
}
