package cmd

import "context"

// readFleetUse is what a fleet's round reads of what its agents use: each item's spend against
// its budget, and each agent's context against its limit.
func readFleetUse(ctx context.Context, fl *crew, r *StatusReport) {
	fl.readBudgets(ctx, r)
	readContexts(ctx, fl.Roster, r, fl.Homes, fleetNow(), contextLimits(fl.Dirs, fl.Roster))
}
