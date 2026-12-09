package hooks

import (
	"testing"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/phase"
)

// The brief says a question is recorded exactly where the ask guard records
// it: in an unattended state, for an agent the ask list names unless its
// ask mode is block, and for one with no lead; never in an attended state,
// an unread one, or for an agent with a lead the list leaves out, who is
// refused.
//
// What it costs when this fails: the brief tells the hub its question is
// recorded while the guard holds it at the dialog, or the reverse.
func TestTheBriefRecordsWhereTheGuardDoes(t *testing.T) {
	t.Parallel()
	night := phase.Reading{Configured: true, Rules: formation.PhaseRules{Unattended: true, Ask: []string{"hub"}}}
	blocks := phase.Reading{Configured: true, Rules: formation.PhaseRules{Unattended: true, Ask: []string{"hub"}, AskMode: formation.AskBlock}}
	day := phase.Reading{Configured: true, Rules: formation.PhaseRules{}}
	hub := formation.Agent{Name: "hub", Role: "lead"}
	builder := formation.Agent{Name: "builder-2", Role: "builder", ReportsTo: "shop-lead"}
	top := formation.Agent{Name: "builder-9", Role: "builder"}
	for _, c := range []struct {
		name string
		r    phase.Reading
		a    formation.Agent
		mode string
		want bool
	}{
		{"the hub at night", night, hub, "", true},
		{"the hub at night, its own block", night, hub, formation.AskBlock, false},
		{"the hub at night, the state's block", blocks, hub, "", false},
		{"the hub at night, its own record over the state's block", blocks, hub, formation.AskRecord, true},
		{"a builder with a lead at night", night, builder, "", false},
		{"a builder with no lead at night", night, top, formation.AskBlock, true},
		{"the hub by day", day, hub, "", false},
	} {
		if got := recordsAsk(c.r, c.a, c.mode); got != c.want {
			t.Errorf("%s: records %v, want %v", c.name, got, c.want)
		}
	}
}
