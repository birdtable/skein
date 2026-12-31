package agentrows

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Shown sends what a screen shows of one fleet's agents through Rows: one
// message for every agent that moved, and none where none did. It keeps what
// it last sent and compares with no row read back, so one just started sends
// each agent once, and the Engine writes only what differs from the row it
// holds.
// It is for one goroutine at a time.
type Shown struct {
	Rows    spec.ShownAgents
	Project string
	// held is each agent as the Engine last took it.
	held map[string]spec.AgentShown
	// owed is each agent's unsaved work read and not yet taken. It goes
	// whatever was sent before it: a stop tells the Engine of that work too,
	// so what this last sent of it may not be what the row holds.
	owed map[string]*spec.ShownWork
	// roster is the fleet's agents when its rows last held no other (Keep),
	// nil before that.
	roster map[string]bool
}

// Keep drops the row of each agent the fleet's roster no longer names, those
// an earlier worker left among them, and forgets what was sent of it, so one
// that comes back is sent whole. The rows are read where the roster moved
// since they last held no other agent, so a quiet round asks nothing. A
// roster of no agent drops nothing.
func (s *Shown) Keep(ctx context.Context, roster []string) error {
	now := make(map[string]bool, len(roster))
	for _, a := range roster {
		now[a] = true
	}
	if len(now) == 0 || maps.Equal(now, s.roster) {
		return nil
	}
	maps.DeleteFunc(s.held, func(a string, _ spec.AgentShown) bool { return !now[a] })
	maps.DeleteFunc(s.owed, func(a string, _ *spec.ShownWork) bool { return !now[a] })
	rows, err := s.Rows.AgentsShown(ctx, s.Project)
	if err != nil {
		return err
	}
	var gone []string
	for _, r := range rows {
		if !now[r.Agent] {
			gone = append(gone, r.Agent)
		}
	}
	if len(gone) > 0 {
		if err := s.Rows.DropShown(ctx, s.Project, gone); err != nil {
			return err
		}
	}
	s.roster = now
	return nil
}

// Send sends each of told that differs from what was last sent. One that
// can't be kept is left out and named in the error, and the rest go. A send
// that fails keeps nothing, so the next sends it again.
func (s *Shown) Send(ctx context.Context, now time.Time, told []spec.AgentShown) error {
	s.Owe(nil)
	var refused []error
	var moved, next []spec.AgentShown
	sends := map[string]bool{}
	for _, t := range told {
		if err := t.Check(); err != nil {
			refused = append(refused, err)
			continue
		}
		if t.Work != nil {
			s.owed[t.Agent] = t.Work
		}
		t.Work = nil
		n, differs := s.held[t.Agent].With(t, now)
		if t.Work = s.owed[t.Agent]; differs || t.Work != nil {
			moved, next, sends[t.Agent] = append(moved, t), append(next, n), true
		}
	}
	for agent, w := range s.owed {
		if !sends[agent] {
			moved = append(moved, spec.AgentShown{Agent: agent, Work: w})
		}
	}
	if len(moved) > 0 {
		if err := s.Rows.ShowAgents(ctx, s.Project, moved); err != nil {
			return errors.Join(append(refused, err)...)
		}
	}
	clear(s.owed)
	if s.held == nil {
		s.held = map[string]spec.AgentShown{}
	}
	for _, n := range next {
		s.held[n.Agent] = n
	}
	return errors.Join(refused...)
}

// Owe has the next send tell read, unsaved work by agent.
func (s *Shown) Owe(read map[string]*spec.ShownWork) {
	if s.owed == nil {
		s.owed = map[string]*spec.ShownWork{}
	}
	maps.Copy(s.owed, read)
}

// Work is the unsaved work last read of each agent: its row's, or what is
// still to be sent, which is all of it where the rows can't be read.
func (s *Shown) Work(ctx context.Context) map[string]*spec.ShownWork {
	rows, err := s.Rows.AgentsShown(ctx, s.Project)
	if err != nil {
		rows = nil
	}
	work := WorkOf(rows)
	maps.Copy(work, s.owed)
	return work
}

// WorkOf is the unsaved work each of rows holds, by agent, with none for an
// agent whose folder was not read yet.
func WorkOf(rows []spec.AgentShown) map[string]*spec.ShownWork {
	work := make(map[string]*spec.ShownWork, len(rows))
	for _, r := range rows {
		if r.Work != nil {
			work[r.Agent] = r.Work
		}
	}
	return work
}

// Begun sends each agent of turns, by when its turn began, as working. One
// already shown working, or shown since in a state it came to later, is left
// to the round that read it, and so is one the roster does not name.
func (s *Shown) Begun(ctx context.Context, now time.Time, turns map[string]time.Time) error {
	var told []spec.AgentShown
	for agent, at := range turns {
		if s.roster != nil && !s.roster[agent] {
			continue
		}
		if t, changed := Working(spec.AgentShown{Agent: agent, State: s.held[agent].State}, at); changed {
			told = append(told, t)
		}
	}
	return s.Send(ctx, now, told)
}

// Working is a, whose turn began at, shown working by that event, and whether
// that changed it: false where it works already, or came to its state since.
// What it needed of a person goes with the wait it was shown in; any other
// need stays.
func Working(a spec.AgentShown, at time.Time) (spec.AgentShown, bool) {
	was := a.State
	if was != nil && (was.State == string(contract.Working) || was.Since.After(at)) {
		return a, false
	}
	a.State = &spec.ShownState{State: string(contract.Working), Source: contract.SourceHook, Since: at}
	if was != nil && was.State == string(contract.WaitingOnYou) {
		a.Need = &spec.ShownNeed{}
	}
	return a, true
}
