package spec

import "testing"

// A run proves a tier of a tree only where it ran a command the tier names,
// ended 0, and ran on that clean tree, asked by the whole hash or seven
// characters or more of it. A red run, one still running, one on a dirty
// tree, one of another tier and a hash too short to name one tree prove
// nothing.
//
// What it costs when this fails: a red or unfinished run is taken for a
// proof, and a push of that tree skips its check.
func TestARunProvesOnlyItsTierOfItsCleanTreeWhenGreen(t *testing.T) {
	t.Parallel()
	const tree = "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9"
	zero, one := 0, 1
	green := JobRun{Exit: &zero, Tree: tree, Proves: "stop"}
	for _, c := range []struct {
		name       string
		r          JobRun
		tier, tree string
		want       bool
	}{
		{"green, whole hash", green, "stop", tree, true},
		{"green, seven characters", green, "stop", tree[:7], true},
		{"six characters", green, "stop", tree[:6], false},
		{"another tree", green, "stop", "e94de7d", false},
		{"another tier", green, "fast", tree, false},
		{"no tier asked", JobRun{Exit: &zero, Tree: tree}, "", tree, false},
		{"red", JobRun{Exit: &one, Tree: tree, Proves: "stop"}, "stop", tree, false},
		{"still running", JobRun{Tree: tree, Proves: "stop"}, "stop", tree, false},
		{"a dirty tree", JobRun{Exit: &zero, Proves: "stop"}, "stop", tree, false},
	} {
		if got := c.r.Proof(c.tier, c.tree); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
