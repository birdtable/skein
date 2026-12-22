package repo

// A fleet's loop runs beside other fleets' in one process, where a panic in
// any goroutine ends them all. So a goroutine the loop starts goes through
// internal/kernel/step, whose Go and Guard end the one step it was started
// in.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

// loopFolders are the folders whose packages a fleet's round reaches.
func loopFolders() []string {
	return []string{
		"internal/adapters/", "internal/app/", "internal/domain/", "internal/engine/orchestrator/", "internal/facts/", "internal/kernel/",
		"internal/phase/", "internal/plan/", "internal/standdown/", "internal/talk/", "internal/watch/",
	}
}

// bareGoroutines is each file that starts a goroutine with no guard still,
// how many, and why. A file not named has none, and a count only falls.
func bareGoroutines() map[string]int {
	return map[string]int{
		"internal/kernel/step/step.go": 2, // the guard itself

		// one process a fleet, which these are the process's own of: they go with it
		"internal/adapters/daylog/daylog.go":  1,
		"internal/app/engine/memory.go":       1,
		"internal/app/engine/workermemory.go": 1,
		"internal/app/enginecmd/enginecmd.go": 1,

		// a person's command, never a round
		"internal/adapters/proc/engine.go":       1, // starts the Engine, where none is up
		"internal/adapters/machine/hostfault.go": 1,
		"internal/app/doctor/access_git.go":      1,

		// a round's, not guarded yet
		"internal/adapters/gitread/run.go":           1,
		"internal/app/lifecycle/arm.go":              1,
		"internal/engine/orchestrator/loop/holds.go": 1,
		"internal/facts/ledger/index.go":             1, // its readers hand it no context
		"internal/plan/wait.go":                      1,
		"internal/plan/watch.go":                     1,
	}
}

// startsBare is how many goroutines src starts, by a go statement or a
// group's Go, with neither step.Guard nor step.Run in what it starts.
func startsBare(p string, src []byte) (int, error) {
	f, err := parser.ParseFile(token.NewFileSet(), p, src, parser.SkipObjectResolution)
	if err != nil {
		return 0, err
	}
	n := 0
	ast.Inspect(f, func(node ast.Node) bool {
		switch s := node.(type) {
		case *ast.GoStmt:
			if !guarded(s.Call) {
				n++
			}
		case *ast.CallExpr:
			if sel, ok := s.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Go" && len(s.Args) == 1 && !guarded(s.Args[0]) {
				n++ // step.Go takes two
			}
		}
		return true
	})
	return n, nil
}

// guarded is whether n calls step.Guard or step.Run.
func guarded(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Guard" || sel.Sel.Name == "Run") {
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == "step" {
				found = true
			}
		}
		return !found
	})
	return found
}

// Every goroutine a round's packages start is guarded, but for the files
// named with their count, and each kind of bare one is seen.
//
// What it costs when this fails: a panic in one fleet's round ends the
// Engine, and every tool call of every fleet on the machine is refused.
func TestAGoroutineOfTheLoopIsGuarded(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]int{
		"go func() { work() }()":                                   1,
		"go r.work()":                                              1,
		"wg.Go(func() { work() })":                                 1,
		"g.Go(func() error { return work() })":                     1,
		"step.Go(ctx, func() { work() })":                          0,
		"g.Go(step.Guard(ctx, work))":                              0,
		"go func() { got <- step.Guard(ctx, work)() }()":           0,
		"wg.Go(func() { _ = step.Run(ctx, step.Limits{}, work) })": 0,
	} {
		if n, err := startsBare("planted.go", []byte("package p\nfunc f() {\n"+src+"\n}\n")); err != nil || n != want {
			t.Errorf("%s: %d bare, %v; want %d", src, n, err, want)
		}
	}
	bare, seen := bareGoroutines(), 0
	for p, file := range repoTree(t) {
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || !slices.ContainsFunc(loopFolders(), func(d string) bool { return strings.HasPrefix(p, d) }) {
			continue
		}
		seen++
		n, err := startsBare(p, file.Data)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		if n != bare[p] {
			t.Errorf("%s starts %d goroutines with no guard, want %d: start each through step.Go or step.Guard (internal/kernel/step), and lower its count here where one was guarded", p, n, bare[p])
		}
		delete(bare, p)
	}
	for p := range bare {
		t.Errorf("%s is named here and is gone: take its row out", p)
	}
	if seen < 100 {
		t.Errorf("%d files were read, too few to be the loop's packages", seen)
	}
}
