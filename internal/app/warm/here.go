package warm

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/facts/warmed"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Seat is an agent of a project on this machine, the repo its worktree
// holds, and its lead, who is told with it of a setup run that failed,
// through Inbox, or the build's where it is nil.
type Seat struct {
	Dirs                       paths.Dirs
	Project, Agent, Repo, Lead string
	Inbox                      spec.Inbox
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
	p, err := Decide(root, s.Repo, rec, step, again)
	p.Notify = s.notify
	return p, err
}

// notify posts text to the seat's agent and to its lead, each a note in its
// inbox, from the agent.
func (s Seat) notify(ctx context.Context, text string) error {
	in := s.Inbox
	if in == nil {
		wired, err := spec.WiredInbox()
		if err != nil {
			return err
		}
		in = wired
	}
	at := time.Now().UTC()
	var errs []error
	for _, to := range []string{s.Agent, s.Lead} {
		if to == "" {
			continue
		}
		id := fmt.Sprintf("setup-%s-%s-%s", s.Agent, to, at.Format("20060102T150405.000"))
		errs = append(errs, in.Post(ctx, s.Dirs.State, s.Project, to, spec.InboxNote{ID: id, At: at, From: s.Agent, Text: text}))
	}
	return errors.Join(errs...)
}
