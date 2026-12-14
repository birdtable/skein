package gaterule

import "testing"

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
