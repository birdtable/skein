package loop

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/holdfake"
	"github.com/birdtable/skein/internal/plan"
)

// oneHold is a stand with one set of holds for the whole test.
type oneHold struct {
	keeps
	rows spec.HoldRows
}

func (s *oneHold) Holds() plan.Holds { return plan.HoldsIn(s.rows, "acme") }

// An agent parked for its full Remote Control name is read back as one the
// next round resumes, and an agent a person or a round parked for anything
// else is not.
//
// What it costs when this fails: an agent closed for its link's name stays
// down until a person starts it, or every parked agent is started again.
func TestAParkForALinksNameIsResumedByTheNextRound(t *testing.T) {
	t.Parallel()
	s := &oneHold{rows: &holdfake.Holds{}}
	c := &Crew{Stand: s, Launcher: &closes{}, Watching: true, Now: func() time.Time { return time.Unix(100, 0) },
		SweepOnly: "none", // no agent's held notes are counted here
		Again:     func(context.Context, plan.Agent, plan.Observed) Fresh { return Fresh{Live: true, State: contract.Idle} }}
	idle := plan.Observed{State: contract.Idle}
	for name, relinks := range map[string]bool{"hub": true, "builder": false} {
		if _, err := c.Park(t.Context(), plan.Agent{Name: name}, plan.Action{Agent: name, Reason: "idle", Relinks: relinks}, idle); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Holds().HoldParked(t.Context(), "scout", "operator", "", c.Now()); err != nil {
		t.Fatal(err)
	}
	c.Agents = []plan.Agent{{Name: "hub"}, {Name: "builder"}, {Name: "scout"}, {Name: "docs"}}
	if err := c.HoldStopped(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, a := range c.Agents {
		if a.Relinking != (a.Name == "hub") || a.Parked != (a.Name != "docs") {
			t.Errorf("%s: relinking %v, parked %v", a.Name, a.Relinking, a.Parked)
		}
	}
}
