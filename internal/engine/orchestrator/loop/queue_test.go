package loop

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// A round's plan reads as the fleet's queue: each agent once, held back by
// a queue or a wait (with its lift time), started by a start, resume or
// restart, unread where the plan refused it, and judged otherwise; a plan
// that could not read Claude's list, or anything else, is not whole.
//
// What it costs when this fails: a start a person queued is withdrawn from
// the fleet's queue because one round could not read something.
func TestARoundsPlanReadsAsTheFleetsQueue(t *testing.T) {
	t.Parallel()
	until := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	p := plan.Plan{Actions: []plan.Action{
		{Do: plan.Queued, Agent: "builder-2", Until: &until},
		{Do: plan.Worktree, Agent: "hub"},
		{Do: plan.Start, Agent: "hub"},
		{Do: plan.Refused, Agent: "lead"},
		{Do: plan.Wait, Agent: "builder-3"},
		{Do: plan.Leave, Agent: "builder-4"},
		{Do: plan.Clone},
	}}
	got := QueueOf(p)
	want := []spec.QueueSight{
		{Agent: "builder-2", Held: true, Until: until},
		{Agent: "hub", Started: true},
		{Agent: "lead", Unread: true},
		{Agent: "builder-3", Held: true},
		{Agent: "builder-4"},
	}
	if !got.Whole || len(got.Sights) != len(want) {
		t.Fatalf("the plan reads as %+v, want whole and %+v", got, want)
	}
	for i := range want {
		if g, w := got.Sights[i], want[i]; g.Agent != w.Agent || g.Held != w.Held || g.Started != w.Started || g.Unread != w.Unread || !g.Until.Equal(w.Until) {
			t.Errorf("sight %d is %+v, want %+v", i, g, w)
		}
	}
	for _, unread := range []plan.Plan{{Unread: "the phase file"}, {NoList: "claude agents --json did not answer"}} {
		if QueueOf(unread).Whole {
			t.Errorf("a plan with %q unread reads as whole", unread.Unread+unread.NoList)
		}
	}
}
