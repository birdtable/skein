package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// markWorkerCost sets why the Engine is up or down, and r's worker cost and whether its rounds fail or its worker is held, from
// the last rounds the fleet's worker told the Engine, read from the Engine's own run. Where no Engine is
// wired or it is down, nothing is said here: status already says the hook
// events were not read (R5). Any other failure is unread.
func markWorkerCost(ctx context.Context, state, fleet string, r *StatusReport) {
	if EngineLooks == nil || state == "" {
		return
	}
	run, err := EngineLooks(state).OwnRun(ctx)
	switch {
	case engine.IsDown(err):
		r.Engine = whyDown(ctx, state)
		return
	case err != nil:
		r.Unread = append(r.Unread, "the loop's cost: "+err.Error())
		return
	}
	r.Engine = engine.Stays(run)
	for _, p := range run.Processes {
		if p.Fleet == fleet {
			r.Cost, r.Failing = statusread.CostOf(p.Rounds, fleetNow()), statusread.FailingOf(p.Rounds)
			if r.Cost != nil {
				r.Cost.Shared = p.Role == spec.ProcessLoop
			}
			break
		}
	}
	switch k, err := heldKeeping(ctx, state, fleet); { // asked whatever is listed: a held fleet's loop keeps its last rounds there
	case err != nil:
		r.Unread = append(r.Unread, "whether the Engine still keeps the fleet: "+err.Error())
	case k != nil:
		r.Held = &statusread.Held{Since: k.Since, Ends: k.Ends, Acting: k.Acting}
	}
}
