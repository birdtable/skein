package warm

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/facts/warmed"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Seat is an agent of a project on this machine, and the repo its
// worktree holds.
type Seat struct {
	Dirs                 paths.Dirs
	Project, Agent, Repo string
}

// record is where the seat's record of its repo's step is kept.
func (s Seat) record() (string, error) {
	dir, err := s.Dirs.Agent(s.Project, s.Agent)
	if err != nil {
		return "", err
	}
	return warmed.RecordFile(dir, s.Repo), nil
}

// Here is the plan for the seat's worktree holding cwd: its record in the
// agent's state folder, and its template under skein's state.
func Here(s Seat, cwd string, step Step, again bool) (Plan, error) {
	if s.Agent == "" {
		return Plan{}, errors.New("no agent is named here (SKEIN_AGENT), and this folder is no agent's: run it in an agent's worktree")
	}
	root, ok := warmed.Top(cwd)
	if !ok {
		return Plan{}, fmt.Errorf("%s is in no git checkout", cwd)
	}
	rec, err := s.record()
	if err != nil {
		return Plan{}, err
	}
	return Decide(s.Dirs.State, root, s.Repo, rec, step, again)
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
