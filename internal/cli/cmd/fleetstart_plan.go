package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// startPlan is start's plan for o.Name, read from what runs now, with the
// agent marked as a start that names it is, and the plan's action for it.
// Start makes it once, and once more after the parks made for it land. code is nonzero, and said, when nothing could be planned.
func startPlan(ctx context.Context, fl *crew, o StartOptions, parked bool) (plan.Plan, plan.Action, int) {
	fl.readKept(ctx)
	only(fl, o.Name)
	// start names its agent: a stop's hold is the watch's to honour, not this, but one since its hand-off
	for i := range fl.Agents {
		if fl.Agents[i].Name == o.Name {
			fl.Agents[i].Stopped = fl.StopSince(fl.Agents[i])
			fl.Agents[i].Named = true
			// a --fresh it was queued with stands
			fl.Agents[i].Fresh = o.Fresh || fl.Agents[i].Fresh
			fl.Agents[i].Parked = fl.Agents[i].Parked || parked
		}
	}
	p := plan.Make(ctx, fl.World, fl.guards(), fl.Now())
	if p.Unread != "" {
		return p, plan.Action{}, ending.As(ending.Failed, ui.Die("nothing can be planned: %s", p.Unread))
	}
	place(ctx, fl, &p)
	a, _ := actionFor(p, o.Name)
	return p, a, 0
}
