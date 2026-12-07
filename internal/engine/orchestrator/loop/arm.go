package loop

import (
	"context"

	"github.com/birdtable/skein/internal/plan"
)

// arms puts an arm step ahead of the first start of each repo in out whose
// main clone is not armed, and what could not be read into p's warnings.
// A folder a launcher makes on its own machine is not armed here.
func (c *Crew) arms(ctx context.Context, out []plan.Action, p *plan.Plan) []plan.Action {
	done, with := map[string]bool{}, make([]plan.Action, 0, len(out))
	for _, act := range out {
		ag, ok := c.Roster.Agent(act.Agent)
		if act.Starts() && ok && ag.Repo != "" && ag.Dir == "" && !done[ag.Repo] && !c.remote(act.Agent) {
			done[ag.Repo] = true
			main, err := c.Roster.CloneDir(c.Dirs, ag.Repo)
			a, warn := c.Host.ArmStep(ctx, ag.Repo, main, c.Roster.RepoHooks(ag.Repo))
			if err == nil && a != nil {
				with = append(with, plan.Action{Do: plan.Arm, Agent: act.Agent, Kind: act.Kind, Reason: c.Words.ArmLine(*a), Arm: a})
			}
			if err == nil && warn != "" {
				p.Warnings = append(p.Warnings, warn)
			}
		}
		with = append(with, act)
	}
	return with
}
