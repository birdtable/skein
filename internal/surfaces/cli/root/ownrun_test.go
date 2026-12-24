package root

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// ownRun gives t a run of its own: what running the tree, or asking one of its
// commands about its arguments, leaves in the process is put back after t. A
// run of the binary ends with its process, so skein itself puts nothing back.
// Only a serial test calls it, since the state is the process's.
func ownRun(t testing.TB) {
	t.Helper()
	ran, answer, lines, con := ui.Run, answering, cmd.Lines, cmd.Console()
	dry := con.DryRun()
	t.Cleanup(func() {
		ui.Run, answering, cmd.Lines = ran, answer, lines
		con.SetDryRun(dry)
		ui.Fresh()
	})
}

// Every function of the package's tests that runs the tree, or a command's
// argument rule, calls ownRun, so no test starts on what another left.
//
// What it costs when this fails: a test passes or fails by the order it is
// run in. One that left the reason no_name and --no-input on turned two others
// red in a drain's shuffled run, and passed itself.
func TestEveryTestThatRunsTheTreeHasARunOfItsOwn(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("read %d test files: %v", len(files), err)
	}
	ran := 0
	for _, name := range files {
		runs, bare := treeRuns(t, name, nil)
		ran += runs
		for _, f := range bare {
			t.Errorf("%s: %s runs the tree and leaves what the run set: call ownRun(t) first", name, f)
		}
	}
	if ran == 0 {
		t.Error("found no test that runs the tree, so this proves nothing")
	}
}

// The check sees each way a test runs the tree, and a call of ownRun.
//
// What it costs when this fails: the check above passes on a test that leaks.
func TestTheOwnRunCheckSeesEachWayToRunTheTree(t *testing.T) {
	t.Parallel()
	for body, bare := range map[string]bool{
		`_ = r.Execute()`:                        true,
		`_ = r.ExecuteContext(ctx)`:              true,
		`_ = c.ValidateArgs(nil)`:                true,
		`_ = c.Args(c, nil)`:                     true,
		`_ = c.RunE(c, nil)`:                     true,
		`Execute("dev", "")`:                     true,
		`_ = checkGlobals(c, nil)`:               true,
		`t.Run("x", func() { _ = r.Execute() })`: true,
		`ownRun(t); _ = r.Execute()`:             false,
		`_ = c.Flags().Args()`:                   false,
		`c.RunE = nil`:                           false,
	} {
		_, got := treeRuns(t, "x_test.go", "package root\nfunc f() { "+body+" }")
		if (len(got) == 1) != bare {
			t.Errorf("%s: read as bare %v, want %t", body, got, bare)
		}
	}
}

// treeRuns is how many functions of the Go file name run the tree, and which
// of them never call ownRun. src is the file's text, nil to read it.
func treeRuns(t *testing.T, name string, src any) (int, []string) {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	runs, bare := 0, []string(nil)
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		tree, own := false, false
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch by := call.Fun.(type) {
			case *ast.Ident:
				tree = tree || slices.Contains([]string{"Execute", "checkGlobals"}, by.Name)
				own = own || by.Name == "ownRun"
			case *ast.SelectorExpr:
				tree = tree || slices.Contains([]string{"Execute", "ExecuteContext", "ExecuteC", "ValidateArgs"}, by.Sel.Name) ||
					len(call.Args) == 2 && slices.Contains([]string{"Args", "RunE", "Run"}, by.Sel.Name) && !isT(by.X)
			}
			return true
		})
		if tree {
			runs++
			if !own {
				bare = append(bare, fn.Name.Name)
			}
		}
	}
	return runs, bare
}

// isT is whether x is a test's t, whose Run is a subtest's.
func isT(x ast.Expr) bool {
	id, ok := x.(*ast.Ident)
	return ok && id.Name == "t"
}
