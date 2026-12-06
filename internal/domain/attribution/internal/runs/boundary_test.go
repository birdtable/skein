package runs

import (
	"testing"

	"github.com/birdtable/skein/internal/domain/attribution/contract"
)

var base = contract.Facts{Agent: "builder-2", Item: "acme#12", Config: "cfg-a", Session: "s1"}

func with(f func(*contract.Facts)) contract.Facts {
	c := base
	f(&c)
	return c
}

// A run is one agent's work on one item under one configuration version:
// a resumed session and a subagent's spawn stay in it, and a
// changed configuration version or work item opens a new one.
//
// What it costs when this fails: a park and resume splits one ticket's cost
// in two, or a config change is charged to the version before it, and the
// comparison of two versions reads the wrong runs.
func TestRunBoundaries(t *testing.T) {
	for _, c := range []struct {
		name string
		next contract.Facts
		new  bool
		why  string
	}{
		{"the same session's next event", base, false, contract.WhySame},
		{"a resumed session", with(func(f *contract.Facts) { f.Session = "s2" }), false, contract.WhySame},
		{"a subagent spawn", with(func(f *contract.Facts) { f.Session, f.Parent = "s3", "s1" }), false, contract.WhySame},
		{"a changed config version", with(func(f *contract.Facts) { f.Config = "cfg-b" }), true, contract.WhyConfig},
		{"a changed work item", with(func(f *contract.Facts) { f.Item = "acme#13" }), true, contract.WhyItem},
		{"another agent", with(func(f *contract.Facts) { f.Agent = "hub" }), true, contract.WhyAgent},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := Boundary(base, c.next)
			if b.New != c.new || b.Why != c.why || b.Item != c.next.Item {
				t.Errorf("Boundary = %+v, want new=%v why=%q item=%q", b, c.new, c.why, c.next.Item)
			}
		})
	}
	if b := Boundary(contract.Facts{}, base); !b.New || b.Why != contract.WhyFirst {
		t.Errorf("with no run before it: %+v", b)
	}
}

// An event that names no work item is in an unattributed run: never the
// previous run's item, which is a guess, and unattributed events
// in a row stay one unattributed run.
//
// What it costs when this fails: a hub's work between tickets is charged to
// the ticket it last touched, and that ticket's cost reads higher than it was.
func TestUnattributedStaysUnattributed(t *testing.T) {
	none := with(func(f *contract.Facts) { f.Item = "" })
	b := Boundary(base, none)
	if !b.New || b.Item != "" || !b.Unattributed || b.Why != contract.WhyItem {
		t.Errorf("after an item: %+v, want a new unattributed run", b)
	}
	if b := Boundary(none, none); b.New || !b.Unattributed || b.Item != "" || b.Why != contract.WhyNoItems {
		t.Errorf("after an unattributed event: %+v, want the same unattributed run", b)
	}
	if b := Boundary(contract.Facts{}, none); !b.New || !b.Unattributed || b.Item != "" {
		t.Errorf("first and unattributed: %+v", b)
	}
	if b := Boundary(none, base); !b.New || b.Unattributed || b.Item != base.Item {
		t.Errorf("an item after none: %+v", b)
	}
}
