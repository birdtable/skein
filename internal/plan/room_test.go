package plan

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
)

// A start waiting on the cap parks the agent idle longest at its
// prompt at once, once it has been idle ParkFloor, and only that one (one park for one waiter, though more are past their park_after); never a
// top agent or a lead with an agent running
// under it. A park in flight, its process not yet exited, is room already
// made for one waiter, so the rounds before it lands park nobody else.
//
// What it costs when this fails: idle agents hold their seats while a start
// waits; or one park a round until the first lands, so a single waiter puts
// the whole team away; or an agent between two turns of its lead is parked,
// woken at once by the next message, and the queue thrashes.
func TestAWaitParksTheLongestIdleInItsScope(t *testing.T) {
	ctx := context.Background()
	idle := func(d time.Duration) Observed {
		return Observed{Held: true, State: statecontract.Idle, Session: "s", IdleSince: t0.Add(-d)}
	}
	plan := func(b1, b2 Agent, o1, o2 Observed) map[string]Action {
		t.Helper()
		hub, lead, b3 := agent("hub", "lead", "", "", 0, 0), agent("lead-a", "lead", "", "hub", 1, 0), agent("builder-3", "builder", "", "hub", 4, 0)
		p := Make(ctx, World{Project: "acme", Agents: []Agent{hub, lead, b1, b2, b3},
			Observed: map[string]Observed{"hub": idle(time.Hour), "lead-a": idle(time.Hour), "lead-a-w": {}, b1.Name: o1, b2.Name: o2},
			Fleet:    contract.Fleet{Running: 4, Machine: 4}}, guards(4), t0)
		out := map[string]Action{}
		for _, act := range p.Actions {
			out[act.Agent] = act
		}
		if out["builder-3"].Do != Queued {
			t.Fatalf("builder-3 does not wait on the cap: %s", actions(p))
		}
		return out
	}
	b1, b2 := agent("builder-1", "builder", "", "hub", 2, 0), agent("builder-2", "builder", "", "lead-a", 3, 0)

	got := plan(b1, b2, idle(2*time.Minute), idle(time.Minute))
	if act := got["builder-1"]; act.Do != Park || !strings.Contains(act.Reason, "idle 2m0s at its prompt, the longest, and builder-3 waits on the cap") {
		t.Errorf("the longest idle: %s %q", act.Do, act.Reason)
	}
	if got["builder-2"].Do != Leave {
		t.Errorf("idle 1m, under park_after, with the longest parked: %s", got["builder-2"].Do)
	}
	for _, top := range []string{"hub", "lead-a"} {
		if got[top].Do == Park {
			t.Errorf("%s is parked: %q", top, got[top].Reason)
		}
	}

	got = plan(b1, b2, idle(4*time.Minute), idle(3*time.Minute+time.Second))
	if got["builder-1"].Do != Park || !strings.Contains(got["builder-1"].Reason, "idle 4m0s at its prompt, past its park_after of 3m0s") || got["builder-2"].Do != Leave {
		t.Errorf("both past park_after, one waiter: %+v %+v", got["builder-1"], got["builder-2"])
	}

	// The park in flight: builder-1 held parked, its process still running.
	landing := b1
	landing.Parked, landing.OnDemand = true, true
	for round := range 2 {
		got = plan(landing, b2, idle(3*time.Minute), idle(time.Minute))
		if got["builder-1"].Do == Park || got["builder-2"].Do == Park {
			t.Errorf("round %d after the park: %s, %s", round+2, got["builder-1"].Do, got["builder-2"].Do)
		}
	}

	got = plan(b1, b2, idle(5*time.Second), idle(3*time.Second))
	if got["builder-1"].Do == Park || got["builder-2"].Do == Park {
		t.Errorf("idle 5s, under the floor: %q", got["builder-1"].Reason)
	}
}

// A plan for some of the agents (World.Only) parks one of them for a start
// that waits, though one outside has been idle longer, and says nothing of
// those outside.
//
// What it costs when this fails: the park falls on an agent the plan's caller
// may not touch, is dropped, and the start waits with no room made for it.
func TestAPlanForSomeParksOneOfThem(t *testing.T) {
	t.Parallel()
	idle := func(d time.Duration) Observed {
		return Observed{Held: true, State: statecontract.Idle, Session: "s", IdleSince: t0.Add(-d)}
	}
	p := Make(t.Context(), World{Project: "acme",
		Agents: []Agent{agent("hub", "lead", "", "", 0, 0), agent("builder-1", "builder", "", "hub", 1, 0),
			agent("lead-a", "lead", "", "hub", 2, 0), agent("builder-2", "builder", "", "lead-a", 3, 0), agent("builder-3", "builder", "", "lead-a", 4, 0)},
		Observed: map[string]Observed{"hub": idle(time.Hour), "builder-1": idle(time.Hour), "lead-a": idle(time.Hour), "builder-2": idle(time.Minute)},
		Only:     func(name string) bool { return name == "lead-a" || name == "builder-2" || name == "builder-3" },
		Fleet:    contract.Fleet{Running: 4, Machine: 4}}, guards(4), t0)
	got := map[string]string{}
	for _, a := range p.Actions {
		got[a.Agent] = a.Do
	}
	if len(got) != 3 || got["lead-a"] != Leave || got["builder-2"] != Park || got["builder-3"] != Queued {
		t.Errorf("want lead-a left, builder-2 parked and builder-3 queued: %v", got)
	}
}

// A start waiting on the cap, with every idle agent in its scope under
// ParkFloor, is a time the plan comes due on its own: the first of them to
// reach the floor, named for the waiter. A plan that parked for its waiter,
// or that has no waiter, comes due at no time of this rule.
//
// What it costs when this fails: with no other trigger, the park that makes
// room waits for the safety round, a minute or more past the floor, or for
// ever where the safety round is off.
func TestAWaitComesDueWhenAnIdleAgentReachesTheFloor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	idle := func(d time.Duration) Observed {
		return Observed{Held: true, State: statecontract.Idle, Session: "s", IdleSince: t0.Add(-d)}
	}
	hub, b1, b2, b3 := agent("hub", "lead", "", "", 0, 0), agent("builder-1", "builder", "", "hub", 2, 0),
		agent("builder-2", "builder", "", "hub", 3, 0), agent("builder-3", "builder", "", "hub", 4, 0)
	make4 := func(o1, o2 Observed) Plan {
		return Make(ctx, World{Project: "acme", Agents: []Agent{hub, b1, b2, b3},
			Observed: map[string]Observed{"hub": idle(time.Hour), "builder-1": o1, "builder-2": o2},
			Fleet:    contract.Fleet{Running: 3, Machine: 3}}, guards(3), t0)
	}
	p := make4(idle(5*time.Second), idle(20*time.Second))
	next, why := firstDue(p)
	if next == nil || !next.Equal(t0.Add(ParkFloor-20*time.Second)) || why != "an idle agent becomes parkable for builder-3's start" {
		t.Errorf("both under the floor: %v %q, want %s and the waiter named", next, why, t0.Add(ParkFloor-20*time.Second))
	}
	if next, _ := firstDue(make4(idle(time.Minute), idle(20*time.Second))); next != nil {
		t.Errorf("a park made room this round, and the plan comes due at %s", next)
	}
	busy := Observed{Held: true, State: statecontract.Working, Session: "s"}
	if next, _ := firstDue(make4(busy, busy)); next != nil {
		t.Errorf("nobody idle, and the plan comes due at %s", next)
	}
}

// A seat whose own session record says busy is never parked to make room,
// however long the hook events have had it idle: the next one is parked, and
// with every one busy nobody is, now or at a time to come.
//
// What it costs when this fails: a park closes a session in the middle of its
// turn.
func TestASeatWhoseRecordSaysBusyIsNeverParked(t *testing.T) {
	t.Parallel()
	idle := func(d time.Duration, busy bool) Observed {
		return Observed{Held: true, State: statecontract.Idle, Session: "s", IdleSince: t0.Add(-d), Busy: busy}
	}
	hub, b1, b2, b3 := agent("hub", "lead", "", "", 0, 0), agent("builder-1", "builder", "", "hub", 2, 0),
		agent("builder-2", "builder", "", "hub", 3, 0), agent("builder-3", "builder", "", "hub", 4, 0)
	plan := func(o1, o2 Observed) (Plan, map[string]string) {
		p := Make(context.Background(), World{Project: "acme", Agents: []Agent{hub, b1, b2, b3},
			Observed: map[string]Observed{"hub": idle(time.Hour, false), "builder-1": o1, "builder-2": o2},
			Fleet:    contract.Fleet{Running: 3, Machine: 3}}, guards(3), t0)
		out := map[string]string{}
		for _, act := range p.Actions {
			out[act.Agent] = act.Do
		}
		return p, out
	}
	p, got := plan(idle(time.Hour, true), idle(time.Minute, false))
	if got["builder-1"] == Park || got["builder-2"] != Park {
		t.Errorf("builder-1 busy and idle the longest: %s", actions(p))
	}
	p, got = plan(idle(time.Hour, true), idle(5*time.Second, true))
	if got["builder-1"] == Park || got["builder-2"] == Park {
		t.Errorf("both busy: %s", actions(p))
	}
	if next, why := firstDue(p); next != nil {
		t.Errorf("both busy, and the plan comes due at %s: %s", next, why)
	}
}
