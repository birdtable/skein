package repo

// #3460: the session every command prints through (internal/cli/cmd's
// console.go) is set once, before any command runs, by the root's Execute and
// by each test package's TestMain, and a command never assigns it. A test
// that answers questions swaps it for its own through useConsole (or
// atTerminal, which calls it), restored by t.Cleanup: safe only in a serial
// test, since a top-level test that calls t.Parallel waits for the serial
// ones to finish, and never in a file whose tests run in parallel.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// consoleFaults is what the Go file rel, holding src, breaks of the rule above.
func consoleFaults(rel, src string) ([]string, error) {
	// the test helpers that swap the session
	consoleSwaps := []string{"useConsole", "atTerminal"}
	// the files outside tests that may call SetConsole: the root's Execute, the
	// one writer a run has, and console.go, which defines it
	consoleWriters := []string{"internal/surfaces/cli/root/root.go", "internal/cli/cmd/console.go"}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, 0)
	if err != nil {
		return nil, err
	}
	test := strings.HasSuffix(rel, "_test.go")
	var swaps, parallel []int
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			if !test && slices.Contains(consoleSwaps, n.Name.Name) {
				out = append(out, fmt.Sprintf("%s:%d defines %s outside a _test.go file: a test's swap of the session is never one production code can reach", rel, fset.Position(n.Pos()).Line, n.Name.Name))
			}
		case *ast.CallExpr:
			line := fset.Position(n.Pos()).Line
			switch name := calledName(n.Fun); {
			case slices.Contains(consoleSwaps, name):
				swaps = append(swaps, line)
			case name == "Parallel" && len(n.Args) == 0:
				parallel = append(parallel, line)
			case name == "SetConsole" && !test && !slices.Contains(consoleWriters, rel):
				out = append(out, fmt.Sprintf("%s:%d calls SetConsole: the session's one writer is the root's Execute, and a test package's TestMain", rel, line))
			}
		case *ast.AssignStmt:
			if test || filepath.Dir(rel) != "internal/cli/cmd" || rel == "internal/cli/cmd/console.go" {
				return true
			}
			for _, l := range n.Lhs {
				if id, ok := l.(*ast.Ident); ok && id.Name == "con" {
					out = append(out, fmt.Sprintf("%s:%d assigns the session: a command never does, SetConsole is its one writer", rel, fset.Position(n.Pos()).Line))
				}
			}
		}
		return true
	})
	if len(swaps) > 0 && len(parallel) > 0 {
		out = append(out, fmt.Sprintf("%s:%d swaps the session in a file that calls t.Parallel (line %d): a parallel test would print through another test's session", rel, swaps[0], parallel[0]))
	}
	return out, nil
}

// calledName is the name a call is made by: f in f() and x.f().
func calledName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	case *ast.IndexExpr:
		return calledName(f.X)
	}
	return ""
}

// What it costs when this fails: a test that swaps the session beside a
// parallel one makes that one print through the swap, and fails or passes
// by the order the two ran in; or a command that sets the session takes
// over every line printed after it.
func TestTheSessionIsSetOnceAndSwappedOnlyBySerialTests(t *testing.T) {
	t.Parallel()
	tree := repoTree(t)
	for _, p := range filesIn(t, func(rel string) bool {
		return strings.HasSuffix(rel, ".go") && (strings.HasPrefix(rel, "internal/") || strings.HasPrefix(rel, "cmd/"))
	}) {
		src := string(tree[p].Data)
		if !strings.Contains(src, "Console") && !strings.Contains(src, "atTerminal") && !strings.Contains(src, "con ") {
			continue
		}
		faults, err := consoleFaults(p, src)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range faults {
			t.Error(f)
		}
	}
}

// The rule above, against planted source: each break found, and the serial
// swap, the root's call and TestMain's left alone.
func TestTheSessionRuleFindsAPlantedBreak(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		rel, src string
		want     []string
	}{
		{"internal/cli/cmd/x_test.go", "package cmd\nfunc TestA(t *testing.T) { t.Parallel() }\nfunc TestB(t *testing.T) { atTerminal(t, nil) }\n",
			[]string{"x_test.go:3 swaps the session in a file that calls t.Parallel (line 2)"}},
		{"internal/cli/cmd/x.go", "package cmd\nfunc useConsole(t *testing.T, s *ui.Session) {}\n",
			[]string{"x.go:2 defines useConsole outside a _test.go file"}},
		{"internal/cli/cmd/x.go", "package cmd\nfunc Run() { SetConsole(NewConsole()) }\n",
			[]string{"x.go:2 calls SetConsole"}},
		{"internal/cli/cmd/x.go", "package cmd\nfunc Run() { con = NewConsole() }\n",
			[]string{"x.go:2 assigns the session"}},
		{"internal/cli/cmd/x_test.go", "package cmd\nfunc TestMain(m *testing.M) { SetConsole(NewConsole()) }\nfunc TestB(t *testing.T) { useConsole(t, nil) }\n", nil},
		{"internal/surfaces/cli/root/root.go", "package root\nfunc Execute() { cmd.SetConsole(session()) }\n", nil},
	} {
		got, err := consoleFaults(c.rel, c.src)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(c.want) {
			t.Errorf("%s: found %q, want %q", c.rel, got, c.want)
			continue
		}
		for i, w := range c.want {
			if !strings.Contains(got[i], w) {
				t.Errorf("%s: found %q, want it to hold %q", c.rel, got[i], w)
			}
		}
	}
}
