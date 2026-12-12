package warm

import (
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/facts/warmed"
	"github.com/birdtable/skein/internal/kernel/paths"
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

// Here is the plan for the seat's worktree holding cwd, by its record in
// the agent's state folder.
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
	return Decide(root, s.Repo, rec, step, again)
}
