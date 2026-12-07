package plan

import "testing"

// A plan's digest is its actions, agent and what each does, in order: a
// reason that moved leaves it, another action or another order changes it.
//
// What it costs when this fails: the worker applies a plan the person was
// not shown, or refuses one only because a queue place moved.
func TestADigestIsTheActionsNotTheirReasons(t *testing.T) {
	t.Parallel()
	p := Plan{Actions: []Action{{Agent: "hub", Do: Start, Reason: "queued 3rd"}, {Agent: "builder-2", Do: Park}}}
	moved := Plan{Actions: []Action{{Agent: "hub", Do: Start, Reason: "queued 1st"}, {Agent: "builder-2", Do: Park}}}
	other := Plan{Actions: []Action{{Agent: "hub", Do: Queued}, {Agent: "builder-2", Do: Park}}}
	turned := Plan{Actions: []Action{{Agent: "builder-2", Do: Park}, {Agent: "hub", Do: Start}}}
	if p.Digest() != moved.Digest() {
		t.Error("a moved reason changed the digest")
	}
	if p.Digest() == other.Digest() || p.Digest() == turned.Digest() {
		t.Error("another action or order kept the digest")
	}
}
