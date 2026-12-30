package cmd

import (
	"context"
	"slices"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// startPlan is start's plan for o.Name, read from what runs now, with the
// agent marked as a start that names it is, and the plan's action for it.
// Start makes it once, and once more after the parks made for it land. code is nonzero, and said, when nothing could be planned.
func startPlan(ctx context.Context, fl *crew, o StartOptions, parked bool) (plan.Plan, plan.Action, int) {
	p, code := planStarts(ctx, fl, o.Fresh, func(string) bool { return parked }, o.Name)
	if code != 0 {
		return p, plan.Action{}, code
	}
	a, _ := actionFor(p, o.Name)
	return p, a, 0
}

// planStarts is the plan of a start that names the agents named, read from what
// runs now: fresh is its --fresh, and parked whether a pause holds an agent.
func planStarts(ctx context.Context, fl *crew, fresh bool, parked func(string) bool, named ...string) (plan.Plan, int) {
	fl.readKept(ctx)
	only(fl, named...)
	// start names its agent: a stop's hold is the watch's to honour, not this
	for i := range fl.Agents {
		name := fl.Agents[i].Name
		if slices.Contains(fl.tree.run, name) { // no agent of the run is paused for another
			fl.Agents[i].Effective.ParkAfter = roster.Never
			// planned in the order they start in, whatever the queue's would be
			fl.Agents[i].Effective.Priority = len(fl.tree.run) - slices.Index(fl.tree.run, name)
		}
		if slices.Contains(named, name) {
			fl.Agents[i].Stopped = ""
			fl.Agents[i].Named = true
			// a --fresh it was queued with stands
			fl.Agents[i].Fresh = fresh || fl.Agents[i].Fresh
			fl.Agents[i].Parked = fl.Agents[i].Parked || parked(name)
		}
	}
	p := plan.Make(ctx, fl.World, fl.guards(), fl.Now())
	if p.Unread != "" {
		return p, ending.As(ending.Failed, ui.Die("nothing can be planned: %s", p.Unread))
	}
	place(ctx, fl, &p)
	return p, 0
}
