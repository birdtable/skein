package warm

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/facts/warmed"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Here is the plan for the worktree holding cwd, project's agent's, for
// repo's step: its record in the agent's state folder, and its template
// under skein's state.
func Here(d paths.Dirs, project, agent, cwd, repo string, step Step, again bool) (Plan, error) {
	if agent == "" {
		return Plan{}, errors.New("no agent is named here (SKEIN_AGENT), and this folder is no agent's: run it in an agent's worktree")
	}
	root, ok := warmed.Top(cwd)
	if !ok {
		return Plan{}, fmt.Errorf("%s is in no git checkout", cwd)
	}
	dir, err := d.Agent(project, agent)
	if err != nil {
		return Plan{}, err
	}
	return Decide(d.State, root, repo, warmed.RecordFile(dir, repo), step, again)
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
