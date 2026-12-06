package hook

import "testing"

// A roster whose gate is written as [rules.irreversible] holds the lines its
// [gate] commands held, and lets a docs-only push through on its
// allow_paths (#3446).
//
// What it costs when this fails: a roster that moved its gate to the new
// table lets every push through a paused phase.
func TestIrreversibleTagsGateTheSamePush(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	moved := func(agent string) *fixture { return newFixture(t, agent, "paused") }
	for _, line := range []string{"cd ../shop && git push -u origin HEAD", "git -C ../shop push", "make deploy prod"} {
		x := moved("builder-2")
		x.outgoing = []string{"main.go"}
		if x.run("PreToolUse", GuardGate, bash(line)); denied(t, x) == "" {
			t.Errorf("%q passed a paused phase", line)
		}
	}
	docs := moved("builder-2")
	docs.outgoing = []string{"README.md"}
	if docs.run("PreToolUse", GuardGate, bash("git push")); denied(t, docs) != "" {
		t.Errorf("a docs-only push was held: %q", denied(t, docs))
	}
}
