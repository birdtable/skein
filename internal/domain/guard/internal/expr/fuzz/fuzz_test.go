// Package fuzz holds the rule expression's fuzz target: a rule's when is
// written by a team, and skein did not write it.
package fuzz

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/guard/internal/expr"
)

// calls are what each expression that compiles is evaluated over: none of
// anything, a push, and a long line, which a looping expression pays for.
func calls() []expr.Call {
	long := make([]string, 200)
	for i := range long {
		long[i] = fmt.Sprintf("w%d", i)
	}
	return []expr.Call{
		{},
		{Tool: "Bash", Argv: []string{"git", "push", "origin", "main"}, Target: "refs/heads/main", Agent: "builder-2", Kind: "builder", State: "busy"},
		{Tool: "Write", Argv: long, Target: "docs/a.md", Agent: "hub", Kind: "hub", State: "idle"},
	}
}

// FuzzRuleExpr compiles any expression as a rule's when written at a line
// of skein.toml, and evaluates each one that compiles over three calls:
// whatever the team wrote, skein's wrapper (the line it maps an error to,
// the bool it requires, the cost limit) never panics, every compile error
// names skein.toml and a line, and an evaluation gives a yes or no or an
// error, never anything else. The seeds are the package's own expressions,
// nested ones, unterminated ones, one over more than one line, and one that
// loops past the cost limit; seed1 is a deep nest of comprehensions.
func FuzzRuleExpr(f *testing.F) {
	for _, src := range []string{
		`argv[0] == 'git' && 'push' in argv`,
		`tool == 'Bash' && target.startsWith('docs/') && agent == 'builder-2' && kind == 'builder' && state == 'busy'`,
		`((((tool == 'Bash'))))`,
		`argv.exists(a, argv.exists(b, argv.exists(c, a + b + c == 'x')))`,
		`argv.all(a, argv.all(b, argv.all(c, a != b || b != c)))`,
		`tool == 'Bash' &&`,
		`argv[0] == 'git`,
		`(((tool == 'Bash')`,
		"tool == 'Bash'\n  && argv.size() >\n  ",
		`tool`,
		`argv[1000] == 'x'`,
		``,
	} {
		f.Add(src, uint16(7))
	}
	f.Fuzz(func(t *testing.T, src string, line uint16) {
		at := fmt.Sprintf("skein.toml:%d", line)
		p, err := expr.Compile(src, at)
		if err != nil {
			if !strings.HasPrefix(err.Error(), "skein.toml:") {
				t.Fatalf("a compile error that does not name skein.toml and a line: %v", err)
			}
			return
		}
		if p == nil {
			t.Fatal("no error and no program")
		}
		for _, c := range calls() {
			if _, err := p.Eval(c); err != nil && errors.Is(err, expr.ErrCost) && !strings.Contains(err.Error(), fmt.Sprint(expr.CostLimit)) {
				t.Errorf("a cost-limit error that does not say the limit: %v", err)
			}
		}
	})
}
