package loop

import (
	"context"
	"slices"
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

// An agent an Engine stop parked stays down through the rounds until a start
// of the fleet asks it back, and from then on every round starts it, on demand
// or not. The start's own dry run plans it as that. Any other park is left.
//
// What it costs when this fails: the Engine's start brings the whole fleet
// back unasked, or an agent that waited for its lead stays down for good.
func TestAnAgentAskedBackIsStartedByEveryRound(t *testing.T) {
	t.Parallel()
	s := &oneHold{rows: &holdfake.Holds{}}
	for name, whom := range map[string]string{"hub": plan.AskedBack, "builder": plan.EngineStop, "scout": ""} {
		if err := s.Holds().HoldParked(t.Context(), name, "operator", whom, time.Unix(100, 0)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name  string
		crew  Crew
		waits []string // who stays down
	}{
		{"a round", Crew{Watching: true}, []string{"builder", "scout"}},
		{"the worker's fleet start", Crew{Releases: true, Handed: true}, []string{"builder", "scout"}},
		{"a fleet start's dry run", Crew{Releases: true}, []string{"scout"}},
	} {
		c.crew.Stand, c.crew.Launcher, c.crew.SweepOnly = s, &closes{}, "none" // no agent's held notes are counted here
		c.crew.Now = func() time.Time { return time.Unix(100, 0) }
		c.crew.Agents = []plan.Agent{{Name: "hub", OnDemand: true}, {Name: "builder", OnDemand: true}, {Name: "scout"}}
		if err := c.crew.HoldStopped(t.Context()); err != nil {
			t.Fatal(err)
		}
		var waits []string
		for _, a := range c.crew.Agents {
			if !a.Parked {
				t.Errorf("%s: %s is not read as paused, so its hold is never let go", c.name, a.Name)
			}
			if a.OnDemand {
				waits = append(waits, a.Name)
			}
		}
		if !slices.Equal(waits, c.waits) {
			t.Errorf("%s: %v stay down, not %v", c.name, waits, c.waits)
		}
	}
}
