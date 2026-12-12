package hook

import (
	"strings"

	"github.com/birdtable/skein/internal/app/warm"
	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// setupDenied is the deny reason for a shell line that remakes a repo's
// setup outputs by hand (a refuse rule of [repos."owner/name".setup]), in
// a worktree whose outputs skein warm made: "" for any other line, and
// for one whose roster, inputs or record can't be read (R9). An agent
// that never ran skein warm pays one stat a call, and is told nothing.
func setupDenied(in spec.Event, d Deps) string {
	if d.Load == nil || in.Command == "" || !warm.Made(d.Dirs, d.Env.Project, d.Env.Agent) {
		return ""
	}
	p, err := d.Load(d.Env.Project)
	if err != nil || p.Tree == nil || p.Tree.Formation == nil {
		return ""
	}
	a, ok := p.Tree.Formation.Agent(d.Env.Agent)
	if !ok || a.Repo == "" {
		return ""
	}
	step := p.Tree.Formation.RepoSetup(a.Repo)
	if step == nil {
		return ""
	}
	cmds, err := gate.Commands(in.Command)
	if err != nil {
		return ""
	}
	for _, words := range cmds {
		for _, r := range step.Refuse {
			if jobs.Rule(r, words) {
				return warm.Refusal(warm.Seat{Dirs: d.Dirs, Project: d.Env.Project, Agent: d.Env.Agent, Repo: a.Repo}, in.Cwd, warm.Step(*step), strings.Join(words, " "))
			}
		}
	}
	return ""
}
