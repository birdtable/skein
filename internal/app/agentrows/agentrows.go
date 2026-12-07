// Package agentrows is a fleet worker's rows, sent to skein-engine's socket
// each round: first the fleet's Orchestrator row, this machine since the
// worker's first round, wherever the engine has not committed it as it is;
// then its agents' agent_state, where an agent whose state, session or
// launcher moved since this worker last sent it has its row sent whole,
// and a running one that did not has its sign of life sent. The engine's
// one writer commits each; this package keeps only what it last sent, so
// it never reads a row back. A send that fails is said by the caller and
// tried again the next round (R9): the round itself goes on.
package agentrows

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// A Sight is one agent as a round read it: its state, spec.AgentRunning,
// AgentParked or AgentStopped, the session it runs or keeps for a resume,
// and the launcher that hosts it. An agent whose state could not be read
// has no sight, and nothing is sent for it (R5).
type Sight struct {
	Agent, State, Session, Launcher string
}

// A Sender sends the rows of one fleet that one machine orchestrates, and
// of the agents it hosts, through Rows.
type Sender struct {
	Rows    spec.EngineRows
	Project string
	Machine string
	// Protocol is the message version the fleet's Orchestrator row says
	// this machine speaks to its hosts, above 0.
	Protocol int
	// Every is the least time between one agent's signs of life: a round
	// sooner than that after the last sends none for it. Zero sends one
	// each round.
	Every time.Duration
	// sent is each agent's row as the engine last committed it.
	sent map[string]spec.AgentState
	// claimed is when this worker began to claim the fleet, its first
	// round, and held the fleet's Orchestrator row as the engine last
	// committed it, nil before.
	claimed time.Time
	held    *spec.Orchestrator
}

// Round sends what a round read at now: for each sight, its row whole
// where nothing was sent for it yet or its state, session or launcher
// moved, since now where its state moved, or else, where it runs and
// Every has passed since the last, its sign of life at now. A
// sign of life the engine holds no row for sends the row whole. A row's
// seen time is now where the agent runs, and otherwise the one last sent,
// or now for an agent this worker has sent nothing for. An engine that
// does not answer ends the round's sends at once, the rest sent next
// round. The fleet's Orchestrator row goes first, where the engine has not
// committed it as it is. Round returns each send that failed, naming its
// agent, or the Orchestrator.
func (s *Sender) Round(ctx context.Context, now time.Time, sights []Sight) []error {
	if s.sent == nil {
		s.sent = map[string]spec.AgentState{}
	}
	if s.claimed.IsZero() {
		s.claimed = now
	}
	var failed []error
	if err := s.orchestrate(ctx); err != nil {
		failed = append(failed, fmt.Errorf("the fleet's Orchestrator: %w", err))
		if errors.Is(err, spec.ErrEngineDown) {
			return failed
		}
	}
	for _, g := range sights {
		err := s.send(ctx, now, g)
		if err == nil {
			continue
		}
		failed = append(failed, fmt.Errorf("%s: %w", g.Agent, err))
		if errors.Is(err, spec.ErrEngineDown) {
			break
		}
	}
	return failed
}

// orchestrate sends the fleet's Orchestrator row, this machine since the
// worker's first round, where the engine has not committed it as it is.
func (s *Sender) orchestrate(ctx context.Context) error {
	o := spec.Orchestrator{Project: s.Project, Place: spec.PlaceMachine, Machine: s.Machine, Since: s.claimed, Protocol: s.Protocol}
	if s.held != nil && *s.held == o {
		return nil
	}
	if err := s.Rows.PutOrchestrator(ctx, o); err != nil {
		return err
	}
	s.held = &o
	return nil
}

// send is g's row whole, or its sign of life, as Round says.
func (s *Sender) send(ctx context.Context, now time.Time, g Sight) error {
	last, ok := s.sent[g.Agent]
	if ok && last.State == g.State && last.Session == g.Session && last.Launcher == g.Launcher {
		if g.State != spec.AgentRunning || now.Sub(last.Seen) < s.Every {
			return nil
		}
		err := s.Rows.SeeAgent(ctx, s.Project, s.Machine, g.Agent, now)
		if !errors.Is(err, spec.ErrNoAgentState) {
			if err == nil {
				last.Seen = now
				s.sent[g.Agent] = last
			}
			return err
		}
	}
	row := spec.AgentState{Project: s.Project, Agent: g.Agent, Machine: s.Machine, State: g.State,
		Session: g.Session, Launcher: g.Launcher, Since: now, Seen: now}
	if ok && last.State == g.State {
		row.Since = last.Since
	}
	if ok && g.State != spec.AgentRunning {
		row.Seen = last.Seen
	}
	if err := s.Rows.PutAgentState(ctx, row); err != nil {
		return err
	}
	s.sent[g.Agent] = row
	return nil
}

// New is the Sender of project's rows on this machine through rows: the
// fleet's Orchestrator speaking the socket's contract, and a running
// agent's sign of life sent once a minute.
func New(rows spec.EngineRows, project string) *Sender {
	return &Sender{Rows: rows, Project: project, Machine: spool.LocalMachine(), Protocol: spec.ContractVersion, Every: time.Minute}
}

// Sights are agents as a round read them in obs, each by its name, on
// the launcher the roster names, launcher, where its own names none and no
// session names one. Running is a session its launcher holds alive, or one
// adopt bound that runs; parked is a park's hold; stopped is any other.
// An agent never started, or whose state was not read, has no sight (R5).
func Sights(agents []plan.Agent, obs map[string]plan.Observed, launcher string) []Sight {
	var out []Sight
	for _, a := range agents {
		o, ok := obs[a.Name]
		if !ok || o.State == contract.Unknown || o.State == contract.NotStarted || o.BoundRuns {
			continue
		}
		g := Sight{Agent: a.Name, State: spec.AgentStopped, Launcher: cmp.Or(o.Handle.Launcher, a.Effective.LauncherOr(launcher))}
		switch {
		case o.Held && !o.Dead, o.Adopted && !o.AdoptedDown:
			g.State, g.Session = spec.AgentRunning, o.Session
		case a.Parked:
			g.State, g.Session = spec.AgentParked, o.Session
		}
		out = append(out, g)
	}
	return out
}
