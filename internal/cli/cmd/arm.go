package cmd

// A repo's hooks, armed in its main clone ahead of the first start that
// needs it and read by doctor and check (#3482): lifecycle's arm, over the
// reads and the armer cmd/skein wires into spec.Wired: gitread's and hatch's.
// No reads arms and reads nothing.

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/plan"
)

// arms puts an arm step ahead of the first start of each repo in out whose
// main clone is not armed, and what could not be read into p's warnings.
// A folder a launcher makes on its own machine is not armed here.
func (fl *crew) arms(ctx context.Context, out []plan.Action, p *plan.Plan) []plan.Action {
	reads, armer := spec.Wired.Arming()
	if reads == nil {
		return out
	}
	done, with := map[string]bool{}, make([]plan.Action, 0, len(out))
	for _, act := range out {
		ag, ok := fl.Roster.Agent(act.Agent)
		if act.Starts() && ok && ag.Repo != "" && ag.Dir == "" && !done[ag.Repo] && !lifecycle.Remote(fl.Launcher, act.Agent) {
			done[ag.Repo] = true
			main, err := fl.Roster.CloneDir(fl.Dirs, ag.Repo)
			a, warn := lifecycle.ArmStep(ctx, reads, armer, ag.Repo, main, fl.Roster.RepoHooks(ag.Repo))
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

// armClone is the apply's arm of a's clone.
func armClone(ctx context.Context, a workspace.Arm) error {
	reads, armer := spec.Wired.Arming()
	if reads == nil {
		return errors.New("this build arms no hooks")
	}
	return lifecycle.ArmNow(ctx, reads, armer, a)
}

// unarmedOf is each clone of clones whose pushes run none of its repo's
// hooks, naming its agents, for doctor and check.
func unarmedOf(ctx context.Context, clones func(func(agent, repo, main, hooks string) bool)) []string {
	reads, armer := spec.Wired.Arming()
	if reads == nil {
		return nil
	}
	return lifecycle.Unarmed(ctx, reads, armer, clones)
}

// pointsOff is status's cheap reading of clones, nothing run (#3482).
func pointsOff(ctx context.Context, clones func(func(agent, repo, main, hooks string) bool)) []string {
	if reads, _ := spec.Wired.Arming(); reads != nil {
		return lifecycle.PointsOff(ctx, reads, clones)
	}
	return nil
}

// printEach prints each of lines under the line above, after prefix, in
// role's colour: doctor's warnings, what it did not read, and its and
// check's hooks.
func printEach(role func(string) string, prefix string, lines []string) {
	for _, l := range lines {
		con.Info("%s", role(prefix+l))
	}
}

// armedIn is doctor's red for the roster at file: each clone whose pushes
// run none of its repo's hooks, naming its agents; nothing where no roster
// loads. It is exit 1 where everything read.
func armedIn(ctx context.Context, d paths.Dirs, file string) []string {
	if t := loadedRoster(d, file); t != nil {
		return unarmedOf(ctx, t.Formation.ClonesIn(d))
	}
	return nil
}

// checkArmed is check's red for clones: each printed, and failed for
// any.
func checkArmed(ctx context.Context, clones func(func(agent, repo, main, hooks string) bool)) int {
	red := unarmedOf(ctx, clones)
	printEach(con.Bad, "hooks: ", red)
	return min(len(red), ending.Code(ending.Failed))
}
