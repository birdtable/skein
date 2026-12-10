package cmd

import (
	"context"
	"time"
)

// budgetsEvery is how often a worker's rounds ask for the usage behind the
// budgets: a budget only warns, so a minute's delay costs nothing.
const budgetsEvery = time.Minute

// budgetsKept is what a round read of the budgets, and when.
type budgetsKept struct {
	at    time.Time
	read  StatusReport
	known bool
}

// readFleetUse is what a fleet's round reads of what its agents use: each item's spend against
// its budget, and each agent's context against its limit. The budgets are read at most once
// a minute, the round between holding what the last read said.
func readFleetUse(ctx context.Context, fl *crew, r *StatusReport) {
	fl.readBudgets(ctx, r)
	readContexts(ctx, fl.Roster, r, fl.Homes, fleetNow(), contextLimits(fl.Dirs, fl.Roster))
}

func (fl *crew) readBudgets(ctx context.Context, r *StatusReport) {
	now := fleetNow()
	if !fl.budgets.known || now.Sub(fl.budgets.at) >= budgetsEvery || now.Before(fl.budgets.at) {
		got := StatusReport{Project: r.Project}
		markBudgets(ctx, fl.Dirs, fl.Roster.Path(), &got)
		fl.budgets = budgetsKept{at: now, read: got, known: true}
	}
	k := fl.budgets.read
	r.usage, r.Budgets = k.usage, k.Budgets
	r.Unread = append(r.Unread, k.Unread...)
}
