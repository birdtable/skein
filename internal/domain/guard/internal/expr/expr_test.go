package expr

import (
	"errors"
	"strings"
	"testing"
)

// A rule's when over the call compiles and evaluates: it holds for a push
// and not for a status, and reads each name it is given.
//
// What it costs when this fails: a rule that reads the call can't be
// written, or holds for the wrong calls.
func TestAnExpressionOverTheCallCompilesAndEvaluates(t *testing.T) {
	t.Parallel()
	p, err := Compile(`argv[0] == 'git' && 'push' in argv`, "skein.toml:7")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		argv []string
		want bool
	}{
		{[]string{"git", "push", "--force"}, true},
		{[]string{"git", "status"}, false},
		{[]string{"make", "push"}, false},
	} {
		got, err := p.Eval(Call{Tool: "Bash", Argv: c.argv})
		if err != nil || got != c.want {
			t.Errorf("%v: %v, %v; want %v", c.argv, got, err, c.want)
		}
	}
	all, err := Compile(`tool == 'Bash' && target.startsWith('docs/') && agent == 'builder-2' && kind == 'builder' && state == 'busy'`, "skein.toml:9")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := all.Eval(Call{Tool: "Bash", Target: "docs/a.md", Agent: "builder-2", Kind: "builder", State: "busy"}); err != nil || !got {
		t.Errorf("every name: %v, %v", got, err)
	}
}

// A type error, a name the call does not have, and an expression that does
// not give a bool are refused at compile, each at the roster's file and
// line, with the column in the expression; a second line of the expression
// is told at the roster's next line.
//
// What it costs when this fails: a roster's mistake is found only when a
// call reaches the rule, on a machine nobody is at, or is told nowhere a
// person can find it.
func TestATypeErrorIsToldAtItsFileAndLine(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ src, want string }{
		{`argv[0] == 1`, "kinds/builder.toml:12, column 9: found no matching overload for '_==_'"},
		{`branch == 'main'`, "kinds/builder.toml:12, column 1: undeclared reference to 'branch'"},
		{`size(argv)`, "kinds/builder.toml:12: the expression gives int, and a rule's when gives a bool"},
		{"tool == 'Bash' &&\n  argv[0] == 2", "kinds/builder.toml:13, column 11: found no matching overload for '_==_'"},
	} {
		p, err := Compile(c.src, "kinds/builder.toml:12")
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%q: %v, %v; want an error starting %q", c.src, p, err, c.want)
		}
	}
}

// An expression whose evaluation runs past the cost limit is stopped and
// refused with ErrCost, never left to run; the same expression over a
// small call is evaluated.
//
// What it costs when this fails: one rule's when loops on a long command
// line and every call that reaches it hangs.
func TestAnExpressionOverTheCostLimitIsRefused(t *testing.T) {
	t.Parallel()
	p, err := Compile(`argv.all(a, argv.all(b, argv.all(c, a + b + c != '')))`, "skein.toml:7")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Eval(Call{Argv: []string{"git", "push"}}); err != nil || !got {
		t.Fatalf("a small call: %v, %v", got, err)
	}
	long := make([]string, 100)
	for i := range long {
		long[i] = "x"
	}
	if got, err := p.Eval(Call{Argv: long}); !errors.Is(err, ErrCost) || got {
		t.Errorf("100 words, a million steps: %v, %v; want ErrCost", got, err)
	}
}
