package cmd

import "context"

// readFleetUse is what a fleet's round reads of what its agents use: each item's spend against
// its budget, and each agent's context.
func readFleetUse(ctx context.Context, fl *crew, r *StatusReport) {
	markBudgets(ctx, fl.Dirs, fl.Roster.Path(), r)
	readContexts(ctx, fl.Roster, r, fl.Homes, fleetNow(), contextLimits(fl.Dirs, fl.Roster))
}
