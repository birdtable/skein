package guard

import (
	"context"

	"github.com/birdtable/skein/internal/domain/guard/internal/teamhook"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/hookrunner"
)

// The team hook's types are teamhook's own, named here for the app.
type (
	// TeamHook is a team hook as its guard runs it.
	TeamHook = teamhook.Hook
	// HookBudget is a team hook's share.
	HookBudget = teamhook.Budget
	// HookVerdict is a team hook's answer on one run.
	HookVerdict = teamhook.Verdict
)

// RunTeamHook runs h on e through r within h's timeout and judges its run
// by h's mode and budget.
func RunTeamHook(ctx context.Context, r hookrunner.Runner, h TeamHook, e spec.Event) HookVerdict {
	return teamhook.Run(ctx, r, h, e)
}
