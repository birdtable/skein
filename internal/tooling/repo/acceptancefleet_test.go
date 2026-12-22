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
	"internal/tooling/acceptance/budgetrun_test.go":    "reads a plan's digest, which the park it measures carries: a measurement, not a journey",
	"internal/tooling/acceptance/detect_crash_test.go": "makes a plan in memory from an unread boot time, which nothing outside the binary can bring about; its journey runs skein's commands",
}

// handedLeft are the acceptance files that hand a fleet to the Engine on its
// socket, each with why it does not do it as a person does.
var handedLeft = map[string]string{ //nolint:gochecknoglobals // the table the test reads
	"internal/tooling/acceptance/budgetrun_test.go":    "measures the Engine and its worker on a database written for it, whose fleet no up made: a measurement, not a journey",
	"internal/tooling/acceptance/enginerest_test.go":   "starts skein-engine over rows it seeded, with a stand-in worker that sleeps: it times when the Engine rests, and no up could seed that fleet",
	"internal/tooling/acceptance/silentbudget_test.go": "measures what an Engine it starts three times costs with nothing to do, which an up's own calls would be counted in: a measurement, not a journey",
}

// Every acceptance case that runs a fleet runs it as a person does: skein's
// commands, and the Engine's worker behind them. None imports the packages
// that make a round or apply a plan, none runs the worker's command itself,
// and none hands a fleet over, or takes it back, on the Engine's socket.
//
// What it costs when this fails: a case passes on a path no person takes,
// a worker run by hand beside the Engine's own or a hand-over that skips
// what up --apply --watch checks and carries, and the path a person does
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
	imported, handed := map[string][]string{}, map[string][]string{}
	for _, rel := range files {
		w := besideTheEngine(t, rel, tree[rel].Data)
		imported[rel], handed[rel] = w.imports, w.hands
		for _, found := range w.runs {
			t.Errorf("%s: drive the fleet with skein's commands through the Engine (keptByTheEngine)", found)
		}
	}
	onlyLeft(t, "loopLeft", loopLeft, imported)
	onlyLeft(t, "handedLeft", handedLeft, handed)
}

// onlyLeft fails t for each way round the Engine found in a file that table,
// called name, does not name, and for each of its rows with no reason or
// whose file has none.
func onlyLeft(t *testing.T, name string, table map[string]string, found map[string][]string) {
	t.Helper()
	for rel, ways := range found {
		if _, ok := table[rel]; ok {
			continue
		}
		for _, way := range ways {
			t.Errorf("%s: drive the fleet with skein's commands through the Engine (keptByTheEngine)", way)
		}
	}
	for rel, why := range table {
		if why == "" {
			t.Errorf("%s: its row in %s says no reason", rel, name)
		}
		if len(found[rel]) == 0 {
			t.Errorf("%s names %s, which no longer goes that way round the Engine: take its row out", name, rel)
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
		"a hand-over":          {head + "var _, _ = client.Own(ctx,\n\tspec.Fleet{})", []string{"a_test.go:2 calls Own"}},
		"a hand-back":          {head + `var _ = engineclient.AtSocket(state).LetGo`, []string{"a_test.go:2 calls LetGo"}},
		"another's Own":        {head + `var _ = Own() + owned.Owner`, nil},
		"skein's commands":     {head + `var _ = run("up", "--apply", "--watch") + run("engine", "start", "--apply")`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := besideTheEngine(t, "a_test.go", []byte(c.src))
			if got := slices.Concat(w.imports, w.runs, w.hands); !slices.Equal(got, c.want) {
				t.Errorf("found %q, want %q", got, c.want)
			}
		})
	}
}

// ways are where a file goes round the Engine, or round a person's way to it:
// each import of a loop package, each list of arguments that runs the
// worker's command, and each use of the socket's own hand-over or hand-back.
type ways struct{ imports, runs, hands []string }

// besideTheEngine is the ways of src, the Go file at path.
func besideTheEngine(t *testing.T, path string, src []byte) (w ways) {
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
			w.imports = append(w.imports, at(i.Pos())+" imports "+pkg)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		var args []ast.Expr
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if x.Sel.Name == "Own" || x.Sel.Name == "LetGo" {
				w.hands = append(w.hands, at(x.Sel.Pos())+" calls "+x.Sel.Name)
			}
		case *ast.CallExpr:
			args = x.Args
		case *ast.CompositeLit:
			args = x.Elts
		}
		for i := 1; i < len(args); i++ {
			if text(args[i-1]) == "engine" && text(args[i]) == "worker" {
				w.runs = append(w.runs, at(args[i].Pos())+" runs engine worker")
			}
		}
		return true
	})
	return w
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
