package warm

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/facts/warmed"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/registry"
)

// ErrNoStep is a worktree whose repo declares no setup step: nothing to do.
var ErrNoStep = errors.New("no setup step")

// Here is the plan for the worktree holding cwd, an agent's of project:
// the roster's step for the agent's repo, its record in the agent's
// state folder, and its template under skein's state.
func Here(d paths.Dirs, project, agent, cwd string, again bool) (Plan, error) {
	if agent == "" {
		return Plan{}, errors.New("no agent is named here (SKEIN_AGENT), and this folder is no agent's: run it in an agent's worktree")
	}
	e, ok, err := registry.Lookup(d, project)
	if err != nil {
		return Plan{}, err
	}
	if !ok {
		return Plan{}, fmt.Errorf("no project called %q is registered on this machine", project)
	}
	p := registry.Open(d, e)
	if p.Formation == nil {
		return Plan{}, fmt.Errorf("%s: %w", e.File, p.Err)
	}
	a, ok := p.Formation.Agent(agent)
	if !ok || a.Repo == "" {
		return Plan{}, fmt.Errorf("%s declares no agent %s with a repo", e.File, agent)
	}
	step := p.Formation.RepoSetup(a.Repo)
	if step == nil {
		return Plan{}, fmt.Errorf("%w: %s declares none for %s ([repos.%q.setup])", ErrNoStep, e.File, a.Repo, a.Repo)
	}
	root, ok := warmed.Top(cwd)
	if !ok {
		return Plan{}, fmt.Errorf("%s is in no git checkout", cwd)
	}
	dir, err := d.Agent(project, agent)
	if err != nil {
		return Plan{}, err
	}
	return Decide(d.State, root, a.Repo, warmed.RecordFile(dir, a.Repo), *step, again)
}

// Built is the build's cloner, as cmd/skein wires it: one that clones
// nothing until platform's module fills the port (register G-641), so each
// worktree runs its step itself. None wired clones nothing too.
func Built() spec.Cloner {
	if c := spec.Wired.Cloner(); c != nil {
		return c
	}
	return none{}
}

// none is a cloner that clones nothing.
type none struct{}

// Clone is spec.ErrNoClone.
func (none) Clone(context.Context, string, string) error { return spec.ErrNoClone }
