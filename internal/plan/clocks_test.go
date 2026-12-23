package plan

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	formation "github.com/birdtable/skein/internal/domain/roster"
	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// clocksOf is p's clocks as "agent rule in", in being the time past t0.
func clocksOf(p Plan) []string {
	var out []string
	for _, c := range p.Clocks() {
		out = append(out, c.Agent+" "+c.Rule+" "+c.At.Sub(t0).String())
	}
	slices.Sort(out)
	return out
}

// firstDue is p's first clock's time and why, nil where nothing waits on one.
func firstDue(p Plan) (*time.Time, string) {
	clocks := p.Clocks()
	if len(clocks) == 0 {
		return nil, ""
	}
	first := slices.MinFunc(clocks, func(a, b spec.Clocked) int { return a.At.Compare(b.At) })
	return &first.At, first.Why
}

// The operator's focus on an agent comes due as it lapses, and one with no
// known end, or already past, at no time.
//
// What it costs when this fails: a note a focus held waits for a round that
// something else starts.
func TestAFocusComesDueAsItLapses(t *testing.T) {
	t.Parallel()
	with := func(name string, until time.Time) Agent {
		a := agent(name, "lead", "", "", 0, 0)
		a.WithYou, a.WithYouUntil = "with you", until
		return a
	}
	p := Make(context.Background(), World{Project: "acme", Agents: []Agent{with("hub", t0.Add(30*time.Minute)), with("core", time.Time{}), with("web", t0)}}, guards(9), t0)
	if got := clocksOf(p); !slices.Equal(got, []string{"hub focus 30m0s"}) {
		t.Errorf("clocks %q, want the hub's focus alone", got)
	}
}

// Each of the plan's rules on a clock names its agent, its rule and its
// time: an idle stand-down at idle_timeout, a restart at restart_after and
// at its gap's end, a park for a waiting start at ParkFloor, and a held
// start at its account's reset.
//
// What it costs when this fails: the rule's timer is set for no agent, or
// not at all, and its time passes with nothing looking.
func TestEachOfThePlansClocksNamesItsAgentAndTime(t *testing.T) {
	t.Parallel()
	idle := func(d time.Duration) Observed {
		return Observed{Held: true, State: statecontract.Idle, Session: "s", IdleSince: t0.Add(-d)}
	}
	crash := 137
	hub, b1, b2 := agent("hub", "lead", "", "", 0, 0), agent("builder-1", "builder", "", "hub", 1, 0), agent("builder-2", "builder", "", "hub", 2, 0)
	b1.Effective.IdleTimeout = "45m"
	down := Agent{Name: "builder-3", Kind: "builder", OnDemand: true}
	for name, c := range map[string]struct {
		w    World
		most int
		want []string
	}{
		"an idle agent": {World{Agents: []Agent{hub, b1}, Observed: map[string]Observed{"hub": idle(time.Hour), "builder-1": idle(5 * time.Minute)},
			Fleet: contract.Fleet{Running: 2, Machine: 2}}, 9, []string{"builder-1 stand_down 40m0s"}},
		"idle since its job ended": {World{Agents: []Agent{hub, b1}, Observed: map[string]Observed{"hub": idle(time.Hour),
			"builder-1": {Held: true, State: statecontract.Idle, Session: "s", IdleSince: t0.Add(-time.Hour), JobEnded: t0.Add(-5 * time.Minute)}},
			Fleet: contract.Fleet{Running: 2, Machine: 2}}, 9, []string{"builder-1 stand_down 40m0s"}},
		"a park for a waiting start": {World{Agents: []Agent{hub, b1, b2}, Observed: map[string]Observed{"hub": idle(time.Hour), "builder-1": idle(10 * time.Second)},
			Fleet: contract.Fleet{Running: 2, Machine: 2}}, 2, []string{"builder-1 park 20s", "builder-1 stand_down 44m50s"}},
		"down with live work": {World{Sweep: Sweep{Restart: true, After: 30 * time.Minute}, Agents: []Agent{down},
			Observed: map[string]Observed{"builder-3": {Live: "1 commit not pushed", RanAt: t0.Add(-time.Minute)}}}, 9, []string{"builder-3 restart 29m0s"}},
		"in its restart gap": {World{Sweep: Sweep{Max: 5, Window: 2 * time.Hour, Gap: time.Minute}, Agents: []Agent{b2},
			Observed: map[string]Observed{"builder-2": {Session: "s", Dead: true, Exit: &crash, Unended: []time.Time{t0.Add(-90 * time.Second), t0.Add(-30 * time.Second)}}}}, 9, []string{"builder-2 restart_gap 30s"}},
	} {
		if got := clocksOf(Make(context.Background(), c.w, guards(c.most), t0)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	reset := t0.Add(3 * time.Hour)
	held := Plan{Actions: []Action{{Agent: "builder-2", Do: Queued, Until: &reset}}}
	if got := clocksOf(held); !slices.Equal(got, []string{"builder-2 " + spec.ClockAccountReset + " 3h0m0s"}) {
		t.Errorf("a start held to its account's reset: %q", got)
	}
}

// An agent no idle_timeout stands down has no stand-down clock: one that
// works, a top agent, one with a live agent under it, one whose timeout is
// never or unset, one already asked, and one whose time has come.
//
// What it costs when this fails: a timer wakes the loop for an agent no
// rule will act on.
func TestAnAgentKeptUpHasNoStandDownClock(t *testing.T) {
	t.Parallel()
	hub, lead, b1 := agent("hub", "lead", "", "", 0, 0), agent("lead-a", "lead", "", "hub", 1, 0), agent("builder-1", "builder", "", "lead-a", 2, 0)
	hub.Effective.IdleTimeout, lead.Effective.IdleTimeout = "45m", "45m"
	o := Observed{Held: true, State: statecontract.Idle, Session: "s", IdleSince: t0.Add(-time.Minute)}
	for name, change := range map[string]func(*Agent, *Observed){
		"working":          func(a *Agent, o *Observed) { a.Effective.IdleTimeout, o.State = "45m", statecontract.Working },
		"timeout never":    func(a *Agent, _ *Observed) { a.Effective.IdleTimeout = formation.Never },
		"timeout unset":    func(*Agent, *Observed) {},
		"already asked":    func(a *Agent, _ *Observed) { a.Effective.IdleTimeout, a.Asleep = "45m", true },
		"a job in hand":    func(a *Agent, o *Observed) { a.Effective.IdleTimeout, o.Job = "45m", "it holds a slot" },
		"past its timeout": func(a *Agent, o *Observed) { a.Effective.IdleTimeout, o.IdleSince = "45m", t0.Add(-time.Hour) },
	} {
		a, ao := b1, o
		change(&a, &ao)
		p := Make(context.Background(), World{Agents: []Agent{hub, lead, a}, Observed: map[string]Observed{"hub": o, "lead-a": o, "builder-1": ao}}, guards(9), t0)
		if got := clocksOf(p); len(got) != 0 {
			t.Errorf("%s: %q, want none", name, got)
		}
	}
}
