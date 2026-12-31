package gate

import (
	"slices"
	"strings"
	"testing"
)

// What it costs when this fails: a gated or denied command goes through behind
// xargs or find, or an ordinary search is refused for a word it was given.
func TestReadGivesTheCommandsXargsAndFindRun(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line string
		want []string
	}{
		{"xargs", nil},
		{"xargs -0 -r", nil},
		{"xargs -0 -P 4 git push", []string{"git push " + FromInput}},
		{"xargs -P4 -n1 -- git push", []string{"git push " + FromInput}},
		{"xargs --max-args 1 --null git push", []string{"git push " + FromInput}},
		{"xargs -I% git -C % push", []string{"git -C " + FromInput + " push"}},
		{"xargs -I {} git push {}", []string{"git push " + FromInput}},
		{"xargs --replace=F git push F", []string{"git push " + FromInput}},
		{"xargs env A=1 git push", []string{"git push " + FromInput}},
		{"xargs -n1 sh -c 'git push'", []string{"git push"}},
		{"xargs xargs git", []string{"xargs git " + FromInput, "git " + FromInput + " " + FromInput}},
		{"skein job a -- xargs git push", []string{"xargs git push", "git push " + FromInput}},
		{"find . -name x", nil},
		{`find . -exec git push {} + -ok ls {} \;`, []string{"git push {}", "ls {}"}},
		{`find . -execdir git push \; -print`, []string{"git push"}},
	} {
		cmds, err := Read(c.line)
		if err != nil {
			t.Errorf("%q: %v", c.line, err)
			continue
		}
		var got []string
		for _, cmd := range cmds[1:] {
			got = append(got, strings.Join(cmd.Words, " "))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q hands on %q, want %q", c.line, got, c.want)
		}
	}
}
