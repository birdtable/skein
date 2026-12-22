package superset

// Superset's move between layouts: an agent whose recorded
// workspace stands in another layout than its config now gives it. An idle
// one's old workspace is archived when the move is applied, and the next
// start makes the new one; a running one's is left until its next start,
// which archives it once its terminal has ended, then makes the new one.

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// Moves are the agents of project whose workspace stands in another layout
// than their config's, in the order of agents.
func (s *Launcher) Moves(ctx context.Context, project string, agents []string) ([]spec.Move, error) {
	got, err := s.workspaces(ctx, project)
	if err != nil {
		return nil, err
	}
	var out []spec.Move
	for _, agent := range agents {
		m, ok, err := s.moveOf(ctx, project, agent, got)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, m)
		}
	}
	return out, nil
}

// moveOf is agent's move, when its workspace in got stands in another
// layout than its config's.
func (s *Launcher) moveOf(ctx context.Context, project, agent string, got map[string]workspace) (spec.Move, bool, error) {
	rec, err := s.readRecord(project, agent)
	if errors.Is(err, os.ErrNotExist) {
		return spec.Move{}, false, nil
	}
	if err != nil {
		return spec.Move{}, false, err
	}
	lay, err := s.layoutOf(agent)
	if err != nil {
		return spec.Move{}, false, err
	}
	name := WorkspaceName(project, agent)
	ws := recorded(rec, got, name)
	if ws == "" || rec.layoutName() == lay.Name() {
		return spec.Move{}, false, nil
	}
	why, _, err := s.held(ctx, agent, rec.Dir, ws)
	if err != nil {
		return spec.Move{}, false, err
	}
	return spec.Move{Launcher: s.Name(), Agent: agent, From: rec.layoutName(), To: lay.Name(), Key: ws, Name: name, Live: why != "", Held: why}, true, nil
}

// Move archives m's old workspace through the layout that made it, once it
// reads again as m: still standing in From, nothing holding it (held).
func (s *Launcher) Move(ctx context.Context, project string, m spec.Move) error {
	return step.Act(ctx, func(ctx context.Context) error { return s.move(ctx, project, m) })
}

func (s *Launcher) move(ctx context.Context, project string, m spec.Move) error {
	got, err := s.workspaces(ctx, project)
	if err != nil {
		return err
	}
	now, ok, err := s.moveOf(ctx, project, m.Agent, got)
	switch {
	case err != nil:
		return err
	case !ok || now.Key != m.Key || now.To != m.To:
		return fmt.Errorf("%s's workspace %s is no longer the move it was read as: %w", m.Agent, m.Name, spec.ErrKept)
	case now.Live:
		return fmt.Errorf("%s: %s, so %s moves at its next start: %w", m.Name, now.Held, m.Agent, spec.ErrKept)
	}
	return s.moveOut(ctx, project, m.Agent, got[m.Key])
}

// moveOut archives agent's workspace w through the layout its record names,
// and forgets the record, so the next start makes one in its new layout.
func (s *Launcher) moveOut(ctx context.Context, project, agent string, w workspace) error {
	rec, err := s.readRecord(project, agent)
	if err != nil {
		return err
	}
	old, err := layoutNamed(rec.layoutName())
	if err != nil {
		return err
	}
	if err := old.Archive(ctx, s, project, agent, w); err != nil {
		return err
	}
	return s.removeRecord(project, agent, w.ID)
}

// movedAtStart is a start's move: agent's workspace stands in another
// layout than lay, and the agent is starting, so its terminal there has
// ended. Anything still holding it (held, dir the folder its record names)
// refuses the start; otherwise the old one is archived, and the workspaces
// are read again.
func (s *Launcher) movedAtStart(ctx context.Context, project, agent, dir string, lay Layout, standing string, before map[string]workspace) (map[string]workspace, error) {
	why, _, err := s.held(ctx, agent, dir, standing)
	if err != nil {
		return nil, err
	}
	w := before[standing]
	if why != "" {
		return nil, fmt.Errorf("%s's workspace %s is to move to %s, and %s, so %s was not started", agent, w.Name, lay.Name(), why, agent)
	}
	if err := s.moveOut(ctx, project, agent, w); err != nil {
		return nil, fmt.Errorf("moving %s's workspace %s to %s: %w", agent, w.Name, lay.Name(), err)
	}
	return s.workspaces(ctx, project)
}

// Layouts is agents grouped by the layout each is to have, with what that
// layout costs Superset's host.
func (s *Launcher) Layouts(agents []string) ([]spec.LayoutUse, error) {
	var out []spec.LayoutUse
	at := map[string]int{}
	for _, agent := range agents {
		lay, err := s.layoutOf(agent)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", agent, err)
		}
		i, ok := at[lay.Name()]
		if !ok {
			i, at[lay.Name()] = len(out), len(out)
			out = append(out, spec.LayoutUse{Launcher: s.Name(), Layout: lay.Name(), Cost: lay.Cost()})
		}
		out[i].Agents = append(out[i].Agents, agent)
	}
	return out, nil
}
