package gaterule

import (
	"regexp"
	"strings"
	"testing"
)

// A gate rule is its Bash(...) pattern, and an allow_paths glob matches a
// path in the repo folder by folder, ** any number of folders and * any
// part of one name: the cases formation's phases test held.
func TestAGateRuleIsItsPatternAndAPathItsGlob(t *testing.T) {
	t.Parallel()
	if p, ok := RulePattern(" Bash(make deploy *) "); !ok || p != "make deploy *" {
		t.Error(p)
	}
	for _, c := range []struct {
		pat, path string
		want      bool
	}{{"docs/**", "docs/runs/a.md", true}, {"**/*.md", "README.md", true}, {"**/*.md", "a/b/c.md", true}, {"docs/**", "src/docs/a", false}, {"*.go", "a/b.go", false}, {"[", "x", false}} {
		if MatchPath(c.pat, c.path) != c.want {
			t.Errorf("%s %s", c.pat, c.path)
		}
	}
}

// RulePattern holds what the expression ^Bash\(([^()]+)\)$ held, and reads a
// rule with no memory of its own: it is asked of each rule at each call.
//
// What it costs when this fails: a deny rule the roster took is not held, or
// a fleet with a thousand of them parses each again for every command.
func TestAGateRuleIsReadAsTheExpressionReadIt(t *testing.T) { //nolint:paralleltest // AllocsPerRun counts the whole process, so nothing runs beside it
	expr := regexp.MustCompile(`^Bash\(([^()]+)\)$`)
	rules := []string{"Bash(git push *)", " Bash( git push ) ", "Bash()", "Bash( )", "Bash", "Bash(", "Bash)", "Bash(a", "bash(a)", "XBash(a)", "Bash(a) b",
		"Bash(a(b)", "Bash(a)b)", "Bash((a))", "Bash(a\nb)", "Read(a)", "", "Bash(a:*)", "Bash (a)", "Bash(\u00e9 *)", "Bash(\xff)"}
	for _, r := range rules {
		want := ""
		if m := expr.FindStringSubmatch(strings.TrimSpace(r)); m != nil {
			want = strings.TrimSpace(m[1])
		}
		if got, ok := RulePattern(r); got != want || ok != (want != "") {
			t.Errorf("%q is %q, %v, want %q", r, got, ok, want)
		}
	}
	if n := testing.AllocsPerRun(10, func() { RulePattern("Bash(git push *)") }); n != 0 {
		t.Errorf("reading a rule takes %v allocations", n)
	}
}
