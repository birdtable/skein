package loop

import (
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/plan"
)

// setupAt is the setup step a start runs beside its session, and the
// plan's words for it: its repo's, where the start makes the agent's
// worktree (made) and the step runs on create. nil and "" otherwise.
func setupAt(f *formation.Formation, made *workspace.Workspace) (*workspace.Setup, string) {
	if f == nil || made == nil || made.Repo == "" {
		return nil, ""
	}
	step := f.RepoSetup(made.Repo)
	if step == nil || !slices.Contains(step.When, formation.SetupOnCreate) {
		return nil, ""
	}
	s := &workspace.Setup{Project: made.Project, Agent: made.Agent, Repo: made.Repo, Dir: made.Dir}
	return s, fmt.Sprintf("then runs %s's setup step, %s, beside its session under skein job %s (skein %s --apply)", made.Repo, strings.Join(step.Run, " "), step.Job, names.Warm)
}

// withSetup is act with the setup step its start runs beside its session,
// where it makes the agent's worktree, made, and names it in its reason.
func (c *Crew) withSetup(act plan.Action, made *workspace.Workspace) plan.Action {
	if s, said := setupAt(c.Roster, made); s != nil && act.Starts() {
		act.Setup, act.Reason = s, act.Reason+"; "+said
	}
	return act
}
