package loop

import (
	"context"

	"github.com/birdtable/skein/internal/plan"
)

// arms puts an arm step ahead of the first start of each repo in out whose
// main clone is not armed, and what could not be read into p's warnings.
// Where the repo's rearm is on, as it is unset, a round of the Engine's
// worker (Watching) with no start of the repo reads its clone too, at the
// first of its agents the plan names, and arms it again when hatch says it
// is not armed: a bump of the pinned hatch on origin's default branch,
// which reads unarmed to every push until then. That read arms only a
// clone already made and warns of nothing: doctor says what it could not
// read. A command's plan, a send's or an up's, reads only the clones of
// the repos it starts in: the rounds rearm the rest, and a send to one
// agent read every repo's clone. A folder a launcher makes on its own
// machine is not armed here, nor a clone that is not there and that out does
// not make: its agent has a folder already, and no push runs from the clone.
func (c *Crew) arms(ctx context.Context, out []plan.Action, p *plan.Plan) []plan.Action {
	starts, clones := map[string]bool{}, map[string]bool{}
	for _, act := range out {
		if act.Do == plan.Clone && act.Clone != nil {
			clones[act.Clone.Dir] = true
		}
		if ag, ok := c.Roster.Agent(act.Agent); ok && act.Starts() {
			starts[ag.Repo] = true
		}
	}
	done, with := map[string]bool{}, make([]plan.Action, 0, len(out))
	for _, act := range out {
		repo, ok := c.armRepo(act)
		switch {
		case !ok || done[repo]:
		case act.Starts():
			done[repo] = true
			with = append(with, c.startArm(ctx, act, repo, clones, p)...)
		case !starts[repo] && c.Watching && c.Roster.RepoRearms(repo):
			done[repo] = true
			with = append(with, c.rearm(ctx, act, repo)...)
		}
		with = append(with, act)
	}
	return with
}

// armRepo is the repo whose main clone act's agent works from, and false
// where no arm step can come before act: the agent is not in the roster,
// has no repo or a folder of its own, act prepares, or it runs on another
// machine.
func (c *Crew) armRepo(act plan.Action) (string, bool) {
	ag, ok := c.Roster.Agent(act.Agent)
	if !ok || ag.Repo == "" || ag.Dir != "" || act.Prepares() || c.remote(act.Agent) {
		return "", false
	}
	return ag.Repo, true
}

// startArm is the arm step ahead of act, a start of repo's first agent,
// where its main clone is not armed, and what could not be read goes into
// p's warnings. clones are the folders the plan clones into.
func (c *Crew) startArm(ctx context.Context, act plan.Action, repo string, clones map[string]bool, p *plan.Plan) []plan.Action {
	main, err := c.Roster.CloneDir(c.Dirs, repo)
	a, warn := c.Host.ArmStep(ctx, repo, main, c.Roster.RepoHooks(repo))
	if err != nil {
		return nil
	}
	if warn != "" {
		p.Warnings = append(p.Warnings, warn)
	}
	if a == nil || a.Folder == "" && !clones[main] { // no folder read: the clone is not there
		return nil
	}
	return []plan.Action{{Do: plan.Arm, Agent: act.Agent, Kind: act.Kind, Reason: c.Words.ArmLine(*a), Arm: a}}
}

// rearm is the arm step for repo's clone in a round with no start of it,
// where the clone is already made and hatch says it is not armed; it warns
// of nothing.
func (c *Crew) rearm(ctx context.Context, act plan.Action, repo string) []plan.Action {
	main, err := c.Roster.CloneDir(c.Dirs, repo)
	a, _ := c.Host.ArmStep(ctx, repo, main, c.Roster.RepoHooks(repo))
	if err != nil || a == nil || a.Folder == "" {
		return nil
	}
	return []plan.Action{{Do: plan.Arm, Agent: act.Agent, Kind: act.Kind, Reason: c.Words.ArmLine(*a), Arm: a}}
}
