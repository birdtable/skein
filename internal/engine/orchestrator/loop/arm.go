package loop

import (
	"context"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// arms puts an arm step ahead of the first start of each repo in out whose
// main clone is not armed, and what could not be read into p's warnings.
// A folder a launcher makes on its own machine is not armed here.
func (c *Crew) arms(ctx context.Context, out []plan.Action, p *plan.Plan) []plan.Action {
	reads, armer := spec.Wired.Arming()
	if reads == nil {
		return out
	}
	done, with := map[string]bool{}, make([]plan.Action, 0, len(out))
	for _, act := range out {
		ag, ok := c.Roster.Agent(act.Agent)
		if act.Starts() && ok && ag.Repo != "" && ag.Dir == "" && !done[ag.Repo] && !lifecycle.Remote(c.Launcher, act.Agent) {
			done[ag.Repo] = true
			main, err := c.Roster.CloneDir(c.Dirs, ag.Repo)
			a, warn := lifecycle.ArmStep(ctx, reads, armer, ag.Repo, main, c.Roster.RepoHooks(ag.Repo))
			if err == nil && a != nil {
				with = append(with, plan.Action{Do: plan.Arm, Agent: act.Agent, Kind: act.Kind, Reason: lifecycle.ArmLine(*a), Arm: a})
			}
			if err == nil && warn != "" {
				p.Warnings = append(p.Warnings, warn)
			}
		}
		with = append(with, act)
	}
	return with
}
