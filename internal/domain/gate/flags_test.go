package gate

import "testing"

// A rule's flag patterns hold on any command's words, not only git
// commit's (#1811): a short flag is read in a cluster of short flags, a
// long one with its =value, in git a flag is read only before -- (any
// other program's dash words after -- are held, closed: R9), and a quoted
// argument that is not an option word is never the flag.
//
// What it costs when this fails: git push -fu origin, or --force=yes,
// goes past a rule that denies a forced push, or a push whose argument
// only names the flag is refused.
func TestFlagPatternsOnAnyCommand(t *testing.T) {
	t.Parallel()
	rules := []string{"git push * -f *", "git push * --force *", "npm run * --force *"}
	cases := []struct {
		line   string
		denied bool
	}{
		{"git push -f origin main", true},
		{"git push -fu origin main", true},
		{"git push -uf origin main", true},
		{"git push --force origin main", true},
		{"git push --force=yes origin main", true},
		{"git push --forc origin main", true},
		{"git push -u origin main", false},
		{"git push --force-with-lease origin main", false},
		{"git push origin -- -f", false},
		{"git push origin main # -f", false},
		{`git push origin "x -f"`, false},
		{"npm run deploy -- --force", true},
		{"npm run deploy -- -x", false},
	}
	for _, c := range cases {
		rule, _, err := Gated(rules, c.line)
		if err != nil {
			t.Errorf("%q: the line was not read: %v", c.line, err)
		}
		if got := rule != ""; got != c.denied {
			t.Errorf("%q denied = %v (by %q), want %v", c.line, got, rule, c.denied)
		}
	}
}
