package loop

import (
	"context"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// asks is a launcher that counts its list asks. The embedded Launcher is nil:
// a round's read calls nothing else of it here.
type asks struct {
	spec.Launcher
	calls []string
}

func (a *asks) Name() string { return "tmux" }

func (a *asks) List(context.Context, string) ([]spec.Handle, error) {
	a.calls = append(a.calls, "list")
	return []spec.Handle{spec.NewHandle("tmux", "builder-2", "acme-builder-2", nil)}, nil
}

func (a *asks) ListAll(context.Context) ([]spec.Labelled, error) {
	a.calls = append(a.calls, "listall")
	return []spec.Labelled{
		{Project: "acme", Handle: spec.NewHandle("tmux", "builder-2", "acme-builder-2", nil)},
		{Project: "other", Handle: spec.NewHandle("tmux", "hub", "other-hub", nil)},
	}, nil
}

// oneAsk is asks as a launcher whose ListAll is its List's own ask.
type oneAsk struct{ *asks }

func (oneAsk) ListsAsOne() {}

// A round lists the launcher once where its ListAll is its List's own ask,
// and the project's held sessions and the machine's count both come of it.
//
// What it costs when this fails: every round asks tmux or Superset twice,
// about 1.7 s each on a loaded machine, and the round's wall time follows.
func TestARoundListsTheLauncherOnce(t *testing.T) {
	t.Parallel()
	a := &asks{}
	c := &Crew{Launcher: oneAsk{a}, Roster: &formation.Formation{Project: "acme"}}
	held, all, err := c.listOnce(t.Context())
	if err != nil || all == nil {
		t.Fatalf("listOnce: %v, listing %v", err, all)
	}
	if len(held) != 1 || held[0].Agent != "builder-2" {
		t.Errorf("held %v, want acme's builder-2 alone", held)
	}
	w := plan.World{Observed: map[string]plan.Observed{}}
	w.Fleet.MachineBy = map[string]int{}
	c.countAll(&w, all.list, all.err)
	if w.Fleet.Machine != 2 || w.Fleet.MachineBy["other"] != 1 {
		t.Errorf("machine count %d by %v, want both projects' sessions", w.Fleet.Machine, w.Fleet.MachineBy)
	}
	if want := []string{"listall"}; !slices.Equal(a.calls, want) {
		t.Errorf("the launcher was asked %v, want %v", a.calls, want)
	}
}

// A launcher whose List holds what its ListAll leaves out is asked twice, as
// it always was.
func TestALauncherThatIsNotOneAskIsAskedTwice(t *testing.T) {
	t.Parallel()
	a := &asks{}
	c := &Crew{Launcher: a, Roster: &formation.Formation{Project: "acme"}}
	held, all, err := c.listOnce(t.Context())
	if err != nil || all != nil || len(held) != 1 {
		t.Fatalf("listOnce: held %v, listing %v, %v", held, all, err)
	}
	w := plan.World{Observed: map[string]plan.Observed{}}
	w.Fleet.MachineBy = map[string]int{}
	c.CountMachine(t.Context(), &w)
	if want := []string{"list", "listall"}; !slices.Equal(a.calls, want) {
		t.Errorf("the launcher was asked %v, want %v", a.calls, want)
	}
}

// A round's launcher list calls are logged, this head's against the two the
// round made before it, for the budget run to read (-v).
//
// What it costs when this fails: the round is back to asking the launcher
// twice, and the budget's wall time no longer has the cut.
func TestARoundsLauncherListCalls(t *testing.T) {
	t.Parallel()
	round := func(l spec.Launcher) {
		c := &Crew{Launcher: l, Roster: &formation.Formation{Project: "acme"}}
		w := plan.World{Observed: map[string]plan.Observed{}}
		w.Fleet.MachineBy = map[string]int{}
		_, all, _ := c.listOnce(t.Context())
		if all != nil {
			c.countAll(&w, all.list, all.err)
		} else {
			c.CountMachine(t.Context(), &w)
		}
	}
	head, before := &asks{}, &asks{}
	round(oneAsk{head})
	round(before) // a launcher that is not one ask: the two calls every round made
	t.Logf("launcher list calls per round: head %d %v, before %d %v", len(head.calls), head.calls, len(before.calls), before.calls)
	if len(head.calls) != 1 || len(before.calls) != 2 {
		t.Errorf("a round asked %d times, want 1, where the old made %d, want 2", len(head.calls), len(before.calls))
	}
}
