package cmd

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/usage"
	"github.com/birdtable/skein/internal/domain/roster"
)

// budgetsEvery is how often a worker's rounds ask for the usage behind the
// budgets: a budget only warns, so a minute's delay costs nothing.
const budgetsEvery = time.Minute

// budgetsKept is what a round last read of the budgets, when, and of which
// tree: a worker asks the Engine for the usage behind them once a minute, not
// each round, and the next round's crew takes it over (reread).
type budgetsKept struct {
	usage.Every
	read StatusReport
	of   *roster.Tree
}

// readBudgets puts into r what the budgets said at the last read, reading
// them again where it is a minute old, or a file its tree came from has moved:
// a tree is kept while its files stand (keptTree).
func (fl *crew) readBudgets(ctx context.Context, r *StatusReport) {
	if fl.budgets.of != fl.Tree {
		fl.budgets = budgetsKept{of: fl.Tree}
	}
	if fl.budgets.Due(fleetNow(), budgetsEvery) {
		fl.budgets.read = StatusReport{Project: r.Project}
		markBudgets(ctx, fl.Dirs, fl.Roster.Path(), &fl.budgets.read)
	}
	k := fl.budgets.read
	r.usage, r.Budgets = k.usage, k.Budgets
	r.Unread = append(r.Unread, k.Unread...)
}
