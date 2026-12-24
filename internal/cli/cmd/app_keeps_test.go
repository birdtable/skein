package cmd

import (
	"slices"
	"testing"

	api "github.com/birdtable/skein/internal/app/query/shape"

	states "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// The app takes each fleet's keeping state from the Engine's answer: kept
// or stopped, each with how many times it ended, kept too where a stopped one starts
// again by itself, and unread for a state this skein
// doesn't know (R5). A fleet with no state is never handed over only where the
// Engine's list says so.
//
// What it costs when this fails: queued agents that nothing starts are said to
// start by themselves, and the person waits.
func TestTheAppReadsWhetherAFleetsQueuedAgentsStart(t *testing.T) {
	t.Parallel()
	w := &tui.World{Fleets: []tui.Fleet{{Name: "acme"}, {Name: "tidy"}, {Name: "beta"}, {Name: "gamma"}, {Name: "delta"}, {Name: "omega"}}}
	keepsOf(w, []spec.Keeping{{Fleet: "tidy", State: spec.KeepingKept, Ends: 2}, {Fleet: "acme", State: spec.KeepingHeld, Ends: 5}, {Fleet: "gamma", State: "new"}, {Fleet: "omega", State: spec.KeepingHeld, Ends: 1, Acting: true}}, func(name string) tui.Keeps {
		if name == "beta" {
			return tui.KeepsNot
		}
		return tui.KeepsUnread
	})
	for i, want := range []tui.Fleet{{Keeps: tui.KeepsStopped, Ends: 5}, {Keeps: tui.KeepsYes, Ends: 2}, {Keeps: tui.KeepsNot}, {Keeps: tui.KeepsUnread}, {Keeps: tui.KeepsUnread}, {Keeps: tui.KeepsYes, Ends: 1}} {
		if f := w.Fleets[i]; f.Keeps != want.Keeps || f.Ends != want.Ends {
			t.Errorf("%s is read as %v after %d ends, want %v after %d", f.Name, f.Keeps, f.Ends, want.Keeps, want.Ends)
		}
	}
}

// Only a person's app moves the last look: an agent's session and a dry run
// read it and have nothing that writes it.
//
// What it costs when this fails: an agent's look, or a dry run, hides from the
// person what failed while they were away.
func TestTheAppMovesTheLastLookForAPersonAlone(t *testing.T) { //nolint:paralleltest // sets the run's dry run
	s := &appSource{}
	if l := s.looks(""); l.Since == nil || l.Mark == nil {
		t.Error("a person's app does not read the last look, or never moves it")
	}
	if l := s.looks("builder"); l.Since == nil || l.Mark != nil {
		t.Error("an agent's session does not read the last look, or moves it")
	}
	swap(t, &ui.Run.DryRun, true)
	if l := s.looks(""); l.Since == nil || l.Mark != nil {
		t.Error("a dry run does not read the last look, or moves it")
	}
}

// Where no Engine has ever run there is no look to read and nothing keeps
// one: the app is told of no reading, so leaving a fleet puts no look. An
// Engine that can't be read is said.
//
// What it costs when this fails: a person who only looks at a new fleet is
// shown an error for a write they never asked for.
func TestTheAppPutsNoLookWhereNoEngineEverRan(t *testing.T) { //nolint:paralleltest // swaps EngineKept
	kept := &contract.Kept{Down: spec.ErrEngineNeverRan}
	swap(t, &EngineKept, func(string) spec.EngineKept { return kept })
	s := &appSource{}
	if got := s.since(t.Context(), "acme"); got.Fleet != "acme" || !got.Read.IsZero() || got.Why != "" {
		t.Errorf("with no Engine ever run, acme's look is %+v, want nothing read and nothing to say", got)
	}
	kept.Down = spec.ErrEngineDown
	if got := s.since(t.Context(), "acme"); got.Why == "" {
		t.Error("an Engine that is down is not said to leave the look unread")
	}
	kept.Down = spec.ErrEngineNotOwned
	if got := s.since(t.Context(), "acme"); !got.NotOwned || got.Why == "" {
		t.Errorf("a fleet the Engine does not own reads as %+v", got)
	}
}

// An overview names the agents its count of running ones was made from: each
// that runs or waits, and no other.
//
// What it costs when this fails: a fleet says 2 running and names none, or
// names an agent that is off.
func TestTheAppNamesTheAgentsThatRun(t *testing.T) {
	t.Parallel()
	got, down := runsOf([]api.Agent{
		{Name: "hub", State: string(states.WaitingOnYou)},
		{Name: "builder", State: string(states.Idle)},
		{Name: "e2e", State: string(states.NotStarted)},
		{Name: "web", State: string(states.StoppedUnexpectedly)},
	})
	want := []tui.AtWork{{Agent: "hub", State: "waiting on you"}, {Agent: "builder", State: "idle"}}
	if !slices.Equal(got, want) || !slices.Equal(down, []string{"web"}) {
		t.Errorf("the agents that run are %+v, want %+v, and those that fell %q", got, want, down)
	}
	tree := membersOf([]api.Agent{
		{Name: "hub", Kind: declaredKind, State: string(states.Idle)},
		{Name: "web", Kind: declaredKind, State: string(states.StoppedUnexpectedly)},
		{Name: "a helper of hub's", Kind: "subagent", State: string(states.Idle)},
	})
	if len(tree) != 2 || tree[0].Status != tui.StatusRunning || tree[1].Name != "web" || tree[1].Status != tui.StatusDown {
		t.Errorf("the tree's agents are %+v", tree)
	}
}
