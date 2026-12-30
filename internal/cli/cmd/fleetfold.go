package cmd

import (
	"context"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/plan"
)

// accountAsked refuses --account from an agent.
func accountAsked(ctx context.Context, asked string) int {
	if asked == "" {
		return 0
	}
	return refuseFlagForAgent(ctx, "--account")
}

// pastLimitFor refuses --past-limit from an agent.
func pastLimitFor(ctx context.Context, asked bool) int {
	if !asked {
		return 0
	}
	return refuseFlagForAgent(ctx, "--past-limit")
}

// only is fl's world with every agent but those named left as it is: start
// starts the agents it names, and the others' turns are theirs. Starting an
// adopted agent by its name is the one way it starts.
func only(fl *crew, named ...string) {
	for i := range fl.Agents {
		is := slices.Contains(named, fl.Agents[i].Name)
		if !is {
			// left as it is: a note held for another wakes it in the watch's
			// round, not in this command's
			fl.Agents[i].OnDemand, fl.Agents[i].Held = true, 0
		} else {
			fl.Agents[i].OnDemand = false
		}
		fl.Agents[i].Adopted = fl.Agents[i].Adopted && !is
	}
	fl.World.Agents = fl.Agents
}

// actionFor is name's action in p: its start, queue, refusal or leave, not
// the clone, worktree and include steps ahead of a start.
func actionFor(p plan.Plan, name string) (plan.Action, bool) {
	for _, a := range p.Actions {
		if a.Agent == name && !a.Prepares() {
			return a, true
		}
	}
	return plan.Action{}, false
}

// A fold is the blocked starts that share one reason, printed as one line:
// a finding that holds back a hundred agents is one text.
type fold struct {
	first, last string
	n           int
}

// blockedFolds is the fold of each reason a start is blocked for but a finding.
func blockedFolds(acts []plan.Action) map[string]*fold {
	out := map[string]*fold{}
	for _, a := range acts {
		if a.Do != plan.Blocked || a.Finding != "" {
			continue
		}
		if out[a.Reason] == nil {
			out[a.Reason] = &fold{first: a.Agent}
		}
		out[a.Reason].last = a.Agent
		out[a.Reason].n++
	}
	return out
}

// line is who the fold names, false for any agent of it but the first.
func (f *fold) line(agent string) (string, bool) {
	switch {
	case agent != f.first:
		return "", false
	case f.n == 1:
		return agent, true
	}
	return f.first + " … " + f.last, true
}

// count is how many a fold of more than one holds.
func (f *fold) count() string {
	if f.n == 1 {
		return ""
	}
	return fmt.Sprintf("  (%d folded)", f.n)
}

// heldBack is an action that holds its start for a reason a retry does not
// change: a guard's refusal, or a folder skein may not make or use.
func heldBack(a plan.Action) bool { return a.Do == plan.Refused || a.Do == plan.Blocked }

// stepsFor is the plan of the named agents' actions alone: each one's start,
// and the steps ahead of it that make what it needs.
func stepsFor(p plan.Plan, named ...string) plan.Plan {
	keep := plan.Plan{Schema: p.Schema, Project: p.Project}
	for _, a := range p.Actions {
		if slices.Contains(named, a.Agent) {
			keep.Actions = append(keep.Actions, a)
		}
	}
	return keep
}
