package loop

import (
	"context"

	"github.com/birdtable/skein/internal/plan"
)

// arms puts an arm step ahead of the first start of each repo in out whose
// main clone is not armed, and what could not be read into p's warnings.
// Where the repo's rearm is on, as it is unset, a round with no start of
// the repo reads its clone too, at the first of its agents the plan names,
// and arms it again when hatch says it is not armed: a bump of the pinned
// hatch on origin's default branch, which reads unarmed to every push until
// then. That read arms only a clone already made and warns of nothing:
// doctor says what it could not read. A folder a launcher makes on its own
// machine is not armed here.
func (c *Crew) arms(ctx context.Context, out []plan.Action, p *plan.Plan) []plan.Action {
	starts := map[string]bool{}
	for _, act := range out {
		if ag, ok := c.Roster.Agent(act.Agent); ok && act.Starts() {
			starts[ag.Repo] = true
		}
	}
	done, with := map[string]bool{}, make([]plan.Action, 0, len(out))
	for _, act := range out {
		ag, ok := c.Roster.Agent(act.Agent)
		if !ok || ag.Repo == "" || ag.Dir != "" || done[ag.Repo] || act.Prepares() || c.remote(act.Agent) {
			with = append(with, act)
			continue
		}
		switch {
		case act.Starts():
			done[ag.Repo] = true
			main, err := c.Roster.CloneDir(c.Dirs, ag.Repo)
			a, warn := c.Host.ArmStep(ctx, ag.Repo, main, c.Roster.RepoHooks(ag.Repo))
			if err == nil && a != nil {
				with = append(with, plan.Action{Do: plan.Arm, Agent: act.Agent, Kind: act.Kind, Reason: c.Words.ArmLine(*a), Arm: a})
			}
			if err == nil && warn != "" {
				p.Warnings = append(p.Warnings, warn)
			}
		case !starts[ag.Repo] && c.Roster.RepoRearms(ag.Repo):
			done[ag.Repo] = true
			main, err := c.Roster.CloneDir(c.Dirs, ag.Repo)
			if a, _ := c.Host.ArmStep(ctx, ag.Repo, main, c.Roster.RepoHooks(ag.Repo)); err == nil && a != nil && a.Folder != "" {
				with = append(with, plan.Action{Do: plan.Arm, Agent: act.Agent, Kind: act.Kind, Reason: c.Words.ArmLine(*a), Arm: a})
			}
		}
		with = append(with, act)
	}
	return with
}
