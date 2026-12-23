package watch

import (
	"slices"
	"testing"
	"time"

	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Every clock of an agent is given, not the first alone, each with its
// rule: a stall and a held note of one agent are two timers.
//
// What it costs when this fails: the later of two is set only once the
// earlier has fired and the agent is read again.
func TestAnAgentsClocksAreEachGivenWithTheirRule(t *testing.T) {
	t.Parallel()
	a := builder
	a.State, a.Held, a.HeldSince = contract.Idle, 1, t0.Add(time.Minute)
	asked := []spec.SpoolEvent{ev(0, spec.SpoolTurnEnd, nil), ev(2, spec.SpoolTurnStart, map[string]any{"from": "shop-lead"})}
	got := Clocks(a, asked, t0.Add(2*time.Minute), Defaults)
	want := []spec.Clocked{
		{Agent: "builder-2", Rule: spec.ClockSilence, At: t0.Add(17 * time.Minute), Why: "builder-2 reaches stall_after with no event"},
		{Agent: "builder-2", Rule: spec.ClockNote, At: t0.Add(6 * time.Minute), Why: "builder-2 has held a note for held_after"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
	if got := Clocks(a, asked, t0.Add(20*time.Minute), Defaults); len(got) != 0 {
		t.Errorf("both past: %+v", got)
	}
}

// An idle agent has a clock for its unpushed work at quiet_after, and one
// for its lead's notice at idle_notice_after where the roster sets it and
// someone but the operator leads it. One that works, or whose idle start
// is unread, has neither.
//
// What it costs when this fails: work no remote has sits at an idle prompt,
// and no lead hears of it.
func TestAnIdleAgentsClocksAreItsQuietAndItsNotice(t *testing.T) {
	t.Parallel()
	a := builder
	a.State, a.IdleSince = contract.Idle, t0
	rules := func(a Agent, notice time.Duration) []string {
		var out []string
		for _, c := range IdleClocks(a, 30*time.Minute, notice, t0.Add(time.Minute)) {
			out = append(out, c.Rule+" "+c.Ref+" "+c.At.Sub(t0).String())
		}
		return out
	}
	if got := rules(a, 20*time.Minute); !slices.Equal(got, []string{"quiet quiet_after 30m0s", "quiet idle_notice_after 20m0s"}) {
		t.Errorf("idle: %q", got)
	}
	if got := rules(a, 0); !slices.Equal(got, []string{"quiet quiet_after 30m0s"}) {
		t.Errorf("no idle_notice_after: %q", got)
	}
	top, working, undated := a, a, a
	top.Parent, working.State, undated.IdleSince = formation.Operator, contract.Working, time.Time{}
	if got := rules(top, 20*time.Minute); !slices.Equal(got, []string{"quiet quiet_after 30m0s"}) {
		t.Errorf("the operator leads it: %q", got)
	}
	if got := append(rules(working, 20*time.Minute), rules(undated, 20*time.Minute)...); len(got) != 0 {
		t.Errorf("working, or its idle start unread: %q", got)
	}
}
