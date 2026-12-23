package plan

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A restart the sweep holds back only for a time is a time the plan comes
// due on its own: an on-demand agent down with live work, started under
// restart_after ago, at its last start plus restart_after, down or with
// its pane dead; an agent that went down after each of its last starts at
// the end of its restart gap. One no clock holds, with no live work, the
// sweep's restart off, or held by the restart bound, comes due at no time.
//
// What it costs when this fails: the worker's rounds start on what moves,
// and nothing moves when restart_after or a gap runs out: the restart waits
// for the safety round, or for ever where it is off.
func TestARestartHeldForATimeComesDueAtIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	crash := 137
	od := Agent{Name: "builder-2", Kind: "builder", OnDemand: true}
	revive := World{Project: "acme", Sweep: Sweep{Restart: true, After: 30 * time.Minute}, Agents: []Agent{od}}
	for _, o := range []Observed{
		{Live: "1 commit not pushed", RanAt: t0.Add(-time.Minute)},
		{Live: "1 commit not pushed", RanAt: t0.Add(-time.Minute), Dead: true, Exit: &crash, Session: "s-1"},
	} {
		revive.Observed = map[string]Observed{"builder-2": o}
		p := Make(ctx, revive, guards(9), t0)
		next, why := firstDue(p)
		if p.Actions[0].Starts() || next == nil || !next.Equal(t0.Add(29*time.Minute)) || why != "builder-2 reaches restart_after, down with live work" {
			t.Errorf("dead %v: %s %q, due %v %q, want 02:29Z and the agent named", o.Dead, p.Actions[0].Do, p.Actions[0].Reason, next, why)
		}
	}
	revive.Observed = map[string]Observed{"builder-2": {RanAt: t0.Add(-time.Minute)}}
	if next, _ := firstDue(Make(ctx, revive, guards(9), t0)); next != nil {
		t.Errorf("no live work, and the plan comes due at %s", next)
	}
	revive.Sweep.Restart = false
	revive.Observed = map[string]Observed{"builder-2": {Live: "1 commit not pushed", RanAt: t0.Add(-time.Minute)}}
	if next, _ := firstDue(Make(ctx, revive, guards(9), t0)); next != nil {
		t.Errorf("[sweep] restart = false, and the plan comes due at %s", next)
	}

	gapped := World{Project: "acme", Sweep: Sweep{Max: 5, Window: 2 * time.Hour, Gap: time.Minute},
		Agents: []Agent{{Name: "builder-2", Kind: "builder"}}}
	gapped.Observed = map[string]Observed{"builder-2": {Session: "s-1", Dead: true, Exit: &crash, Unended: []time.Time{t0.Add(-90 * time.Second), t0.Add(-30 * time.Second)}}}
	p := Make(ctx, gapped, guards(9), t0)
	next, why := firstDue(p)
	if !strings.HasPrefix(p.Actions[0].Reason, RestartWaits) || next == nil || !next.Equal(t0.Add(30*time.Second)) || why != "builder-2's restart gap ends" {
		t.Errorf("in its gap: %q, due %v %q, want 02:00:30Z and the agent named", p.Actions[0].Reason, next, why)
	}
	var five []time.Time
	for i := range 5 {
		five = append(five, t0.Add(time.Duration(i-5)*time.Minute))
	}
	gapped.Observed = map[string]Observed{"builder-2": {Session: "s-1", Dead: true, Exit: &crash, Unended: five}}
	if p := Make(ctx, gapped, guards(9), t0); !p.Actions[0].Bounded {
		t.Errorf("five starts in the window are not held: %q", p.Actions[0].Reason)
	} else if next, _ := firstDue(p); next != nil {
		t.Errorf("held by the bound until skein agent start, and the plan comes due at %s", next)
	}
}
