package loop

import (
	"context"
	"errors"
	"testing"
	"time"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// A crashed on-demand agent's restart that no longer fits as it launches is
// queued with its dead pane kept: the pane is all that tells the next round
// of the crash, which starts the agent once there is room.
//
// What it costs when this fails: after a reboot, with many agents starting
// at once, an on-demand agent whose restart found the room taken is left
// down for good, its pane closed and its work half done.
func TestACrashedAgentsRestartRefusedAtItsLaunchIsMadeByALaterRound(t *testing.T) {
	t.Parallel()
	boot := time.Unix(1_800_000_000, 0).UTC()
	refused := &plan.RoomRefusal{Guard: spec.GuardMemory, Reason: "no room"}
	for _, by := range []string{"the project's room", "the machine's room"} {
		t.Run(by, func(t *testing.T) {
			t.Parallel()
			l := fakelauncher.New()
			l.Hold("acme", "builder")
			l.Exit("acme", "builder", 137)
			agents := []plan.Agent{{Name: "builder", Kind: "builder", OnDemand: true}}
			round := func(full bool) plan.Plan {
				w := plan.World{Project: "acme", Agents: agents, Boot: boot, Observed: map[string]plan.Observed{}}
				held, err := l.List(t.Context(), "acme")
				if err != nil {
					t.Fatal(err)
				}
				for _, h := range held {
					w.Observed[h.Agent] = plan.Observed{Handle: h, Dead: true, RanAt: boot.Add(-time.Hour), EndSeen: spec.No}
				}
				p := plan.Make(t.Context(), w, new(contract.Registry), boot.Add(time.Minute))
				var lines []spec.LedgerLine
				d := launchingOn(l, nil, &lines)
				if full && by == "the project's room" {
					d.Seats = func(context.Context, plan.Agent, plan.Action) error { return refused }
				} else if full {
					d.Room = func(context.Context, plan.Agent, plan.Action) (func(bool), error) { return nil, refused }
				}
				plan.Apply(t.Context(), p, agents, w.Observed, d)
				return p
			}
			round(true)
			if len(l.Started) != 0 {
				t.Fatalf("a start %s refused was launched: %v", by, l.Calls)
			}
			if p := round(false); len(l.Started) != 1 {
				t.Errorf("the round after, with room, launched nothing: planned %+v, called %v", p.Actions, l.Calls)
			}
		})
	}
}

// A crashed agent's restart whose dead pane would not close gives back the
// place it claimed in the machine's room, and launches nothing.
//
// What it costs when this fails: a place and its memory stay claimed for two
// minutes by a start that was never made, and other fleets' starts wait on it.
func TestARestartWhosePaneDoesNotCloseLetsItsPlaceGo(t *testing.T) {
	t.Parallel()
	l := fakelauncher.New()
	h := l.Hold("acme", "builder")
	l.Exit("acme", "builder", 137)
	l.Fail["close"] = errors.New("no answer")
	var lines []spec.LedgerLine
	var told []bool
	d := launchingOn(l, nil, &lines)
	d.Room = func(context.Context, plan.Agent, plan.Action) (func(bool), error) {
		return func(launched bool) { told = append(told, launched) }, nil
	}
	p := plan.Plan{Project: "acme", Actions: []plan.Action{{Do: plan.Restart, Then: plan.Start, Agent: "builder"}}}
	plan.Apply(t.Context(), p, []plan.Agent{{Name: "builder", Kind: "builder"}}, map[string]plan.Observed{"builder": {Handle: h, Dead: true}}, d)
	if len(told) != 1 || told[0] || len(l.Started) != 0 {
		t.Errorf("the claim was told %v, started %v, want it let go once and nothing launched: %v", told, l.Started, l.Calls)
	}
}
