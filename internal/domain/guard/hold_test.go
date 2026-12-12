package guard

import (
	"strings"
	"testing"
)

// The gate refuses a gated line inside a push hold, naming who holds it,
// until what and why, and records the hold's id: a hold on the project
// takes in every push of its agents, one on a repo a push to that repo
// (its case aside) or to a repo that could not be read, and one with a
// branch pattern a push to a branch it matches or to branches that could
// not be read. A hold beats a phase that lets the repo through, and a line
// outside every hold is the phase's to decide.
//
// What it costs when this fails: a frozen repo takes a push mid-train, or
// a hold on one repo stops the whole fleet and its agents ask when it lifts.
func TestAPushInsideAHoldIsRefusedNamingItsOwnerConditionAndReason(t *testing.T) {
	t.Parallel()
	building := HookPhase{Configured: true, Name: "building", Decision: "AC-11", Repos: []string{"*"}}
	hold := func(scope, branch string) Hold {
		return Hold{ID: "h1a2b3c", Scope: scope, Branch: branch, Owner: "hub", Until: "v0.5.0 ships", Reason: "the push hook changes"}
	}
	for _, c := range []struct {
		name string
		hold Hold
		in   func(GateInput) GateInput
		held bool
	}{
		{"the project", hold("acme", ""), nil, true},
		{"another project", hold("tidy", ""), nil, false},
		{"the agent's repo", hold("acme/shop", ""), nil, true},
		{"the repo in another case", hold("Acme/Shop", ""), nil, true},
		{"the remote's repo outranks the agent's", hold("acme/shop", ""), func(g GateInput) GateInput { g.Remote = "acme/hq"; return g }, false},
		{"another repo", hold("acme/web", ""), nil, false},
		{"an unread repo", hold("acme/web", ""), func(g GateInput) GateInput { g.Agent = ""; return g }, true},
		{"a branch the pattern matches", hold("acme/shop", "release/*"), func(g GateInput) GateInput { g.Branches = []string{"main", "release/v1"}; return g }, true},
		{"a branch it does not", hold("acme/shop", "release/*"), func(g GateInput) GateInput { g.Branches = []string{"push-hold"}; return g }, false},
		{"unread branches", hold("acme/shop", "release/*"), func(g GateInput) GateInput { g.BranchesUnread = true; return g }, true},
		{"no project read", hold("acme", ""), func(g GateInput) GateInput { g.Project = ""; return g }, false},
	} {
		g := push("git push")
		g.Phase, g.Project = building, "acme"
		g.Phase.Holds = []Hold{c.hold}
		if c.in != nil {
			g = c.in(g)
		}
		v := Gate(g)
		if !c.held {
			if v.Deny || v.Hold != "" || !strings.Contains(v.Reason, "phase building lets") {
				t.Errorf("%s: %+v, want the phase's decision", c.name, v)
			}
			continue
		}
		if !v.Deny || !v.Held || v.Hold != "h1a2b3c" {
			t.Errorf("%s: %+v, want refused under h1a2b3c", c.name, v)
		}
		for _, says := range []string{"held by hub until v0.5.0 ships: the push hook changes (hold h1a2b3c)", "Don't retry it", "skein hold lists the holds"} {
			if !strings.Contains(v.Reason, says) {
				t.Errorf("%s: %q does not say %q", c.name, v.Reason, says)
			}
		}
	}
}

// The first hold a line is inside is the one that refuses it, and a line
// the gate does not hold is no hold's business.
func TestTheFirstHoldRefusesAndAnUngatedLineIsLeftAlone(t *testing.T) {
	t.Parallel()
	g := push("git push")
	g.Project = "acme"
	g.Phase.Holds = []Hold{
		{ID: "hweb", Scope: "acme/web", Owner: "hub", Until: "noon", Reason: "web"},
		{ID: "hshop", Scope: "acme/shop", Owner: "shop-lead", Until: "noon", Reason: "shop"},
		{ID: "hall", Scope: "acme", Owner: "hub", Until: "noon", Reason: "all"},
	}
	if v := Gate(g); v.Hold != "hshop" || !strings.Contains(v.Reason, "held by shop-lead") {
		t.Errorf("%+v", v)
	}
	g.Rule, g.Words = "", nil
	if v := Gate(g); v.Deny || v.Hold != "" {
		t.Errorf("a line the gate does not hold: %+v", v)
	}
}
