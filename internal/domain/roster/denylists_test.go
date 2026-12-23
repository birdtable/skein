package roster_test

import (
	"strings"
	"testing"
)

// A plain Bash deny with a flag between wildcards, in the roster or a kind
// file, is a warning at its list's line, naming the glob and the [rules]
// table that holds the flag on each command instead; a deny anchored at the
// command's start is said nothing of.
//
// What it costs when this fails: a fleet keeps a deny that refuses a commit
// that skips no hook whenever a command chained after it takes a flag of the
// same letter, and check never says so.
func TestCheckWarnsOnADenyGlob(t *testing.T) {
	t.Parallel()
	glob := `Bash(git commit * -` + `n *)`
	tr := mustTree(t, map[string]string{
		"skein.toml":            smallRoster,
		"kinds/orchestrator.md": "x\n",
		"kinds/builder.toml":    "deny = [\"" + glob + "\", \"Bash(git push --force *)\"]\n",
	})
	var got []string
	for _, w := range tr.Warnings() {
		if strings.Contains(w.Msg, "whole command line") {
			got = append(got, w.String())
		}
	}
	if len(got) != 1 || !strings.HasPrefix(got[0], "kinds/builder.toml:1: "+glob+": this glob reads the whole command line") || !strings.Contains(got[0], "[rules.git_commit_n]") {
		t.Errorf("warnings %q, want one at kinds/builder.toml:1 naming %s and [rules.git_commit_n]", got, glob)
	}
}
