package words

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each counted limit names whose it is and both numbers.
//
// What it costs when this fails: a held start names no limit, so a person
// can't tell which one to raise or make room under.
func TestAFullLimitNamesWhoseItIsAndBothCounts(t *testing.T) {
	t.Parallel()
	for want, l := range map[string]FullLimit{
		"acme's share of this computer is 6 agents, and 6 are running":                         {Guard: spec.GuardCap, Of: "acme", Used: 6, Max: 6},
		"acme's share of this computer is 1 agent, and 1 is running":                           {Guard: spec.GuardCap, Of: "acme", Used: 1, Max: 1},
		"team web's share is 3 agents, and 4 are running":                                      {Guard: spec.GuardShare, Of: "web", Used: 4, Max: 3},
		"at most 2 of kind reviewer run at once, and 2 are running":                            {Guard: spec.GuardKind, Of: "reviewer", Used: 2, Max: 2},
		"this computer runs 50 agents at most, and 50 are running":                             {Guard: spec.GuardMachine, Used: 50, Max: 50},
		"this computer keeps 10 of its 50 places for other fleets, and the other 40 are taken": {Guard: spec.GuardMachine, Used: 40, Max: 50, Kept: 10},
	} {
		if got := l.String(); got != want {
			t.Errorf("%+v reads\n%s, want\n%s", l, got, want)
		}
	}
}
