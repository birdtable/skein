package plan

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// hookBudget bounds the read of a started agent's repo hooks, which runs git:
// past it the lead is not told this start, and the start stands (R9).
const hookBudget = 5 * time.Second

// tellHooks has d.Hooks tell a's lead, once, of each hook of the repo in dir
// that cannot run for want of a program on a's PATH (#1792), once its session
// launched. It never undoes the start: what it could not read or send comes
// back to be logged. With no Hooks it tells nobody.
func (d Deps) tellHooks(ctx context.Context, project string, a Agent, dir string) error {
	if d.Hooks == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, hookBudget)
	defer cancel()
	return d.Hooks(ctx, spec.HookStart{Project: project, Agent: a.Name, Lead: a.Parent, Dir: dir, Path: a.Effective.Env["PATH"], Now: d.now()})
}
