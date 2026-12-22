package plan

import (
	"context"
	"strings"
	"testing"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// Apply claims each start, and launches only what it claimed: a start whose
// agent is claimed already is refused as in flight, and logged as held. A
// claimed start's folder and launch run outside the fleet's turn, after the
// actions that stay in it, and every claim is let go once Apply returns.
//
// What it costs when this fails: a round's turn waits on git and the
// launcher, or two starts of one agent launch two sessions in its worktree.
func TestApplyLaunchesOutsideTheTurnOnlyWhatItClaimed(t *testing.T) {
	t.Parallel()
	x := &applied{l: fakelauncher.New()}
	d := x.deps()
	released := 0
	d.Claim = func(_ context.Context, agent string) (func(), bool) {
		if agent == "b1" {
			return func() {}, false
		}
		return func() { released++ }, true
	}
	var made []string
	d.Provide = func(_ context.Context, w workspace.Workspace) error { made = append(made, w.Dir); return nil }
	var before, after, logged int
	outside := false
	d.Outside = func(ctx context.Context, slow func(context.Context)) {
		before, logged, outside = len(x.l.Calls), len(x.lines), true
		slow(ctx)
		after = len(x.l.Calls)
	}
	agents := []Agent{agent("hub", "lead", "", "", 0, 0), agent("b1", "builder", "", "", 1, 0), agent("late", "builder", "", "", 2, 0)}
	p := Plan{Project: "acme", Actions: []Action{
		{Do: Worktree, Agent: "hub", Reason: "its folder", Workspace: &workspace.Workspace{Dir: "/w/hub"}},
		{Do: Start, Agent: "hub", Reason: "declared, not running"},
		{Do: Worktree, Agent: "b1", Reason: "its folder", Workspace: &workspace.Workspace{Dir: "/w/b1"}},
		{Do: Start, Agent: "b1", Reason: "woken"},
		{Do: Queued, Agent: "late", Reason: "cap 2 reached (2 running)", Position: 1},
	}}
	res := Apply(context.Background(), p, agents, map[string]Observed{}, d)
	if !outside || before != 0 || after != 1 || strings.Join(x.l.Calls, "; ") != "start hub" {
		t.Fatalf("outside %v, launches before it %d and after %d, calls %v", outside, before, after, x.l.Calls)
	}
	if strings.Join(made, " ") != "/w/hub" {
		t.Errorf("folders made %v: only the claimed start's", made)
	}
	if logged != 2 {
		t.Errorf("%d lines were written before the launch, want b1's held and late's queued", logged)
	}
	var b1 Result
	for _, r := range res {
		if r.Agent == "b1" {
			b1 = r
		}
	}
	if b1.Err != LaunchInFlight || b1.Did != "" {
		t.Errorf("b1, claimed already: %+v", b1)
	}
	if released != 1 {
		t.Errorf("%d claims let go, want hub's", released)
	}
}

// An agent whose start is in flight is left to it, whatever else was read
// of it: a dead pane of its last run is not restarted beside the launch.
func TestAStartInFlightIsLeftToIt(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]Observed{"not running": {Launching: true}, "dead pane": {Launching: true, Dead: true}} {
		act, ok, _ := classify(World{}, agent("b1", "builder", "", "", 0, 0), o, t0)
		if !ok || act.Do != Leave || act.Reason != LaunchInFlight {
			t.Errorf("%s: %+v", name, act)
		}
	}
}
