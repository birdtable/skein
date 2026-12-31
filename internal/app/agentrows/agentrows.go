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
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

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
	// timed is what the round's timer fires every, as the engine last
	// committed it, 0 before.
	timed time.Duration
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
func (s *Sender) Round(ctx context.Context, now time.Time, sights []spec.AgentSight) []error {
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
	if rows, ok := s.Rows.(spec.RoundRows); ok {
		if err := s.round(ctx, rows, now, sights); err != nil {
			failed = append(failed, fmt.Errorf("the agents' rows: %w", err))
		}
		return failed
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

// due is what Round sends of g at now, when due: its row whole, or for a sign
// of life the row last sent with its Seen at now.
func (s *Sender) due(now time.Time, g spec.AgentSight) (row spec.AgentState, sign, due bool) {
	last, ok := s.sent[g.Agent]
	if ok && last.State == g.State && last.Session == g.Session && last.Launcher == g.Launcher {
		if g.State != spec.AgentRunning || now.Sub(last.Seen) < s.Every {
			return row, false, false
		}
		last.Seen = now
		return last, true, true
	}
	return s.whole(now, g), false, true
}

// whole is g's row whole at now.
func (s *Sender) whole(now time.Time, g spec.AgentSight) spec.AgentState {
	last, ok := s.sent[g.Agent]
	row := spec.AgentState{Project: s.Project, Agent: g.Agent, Machine: s.Machine, State: g.State,
		Session: g.Session, Launcher: g.Launcher, Since: now, Seen: now}
	if ok && last.State == g.State {
		row.Since = last.Since
	}
	if ok && g.State != spec.AgentRunning {
		row.Seen = last.Seen
	}
	return row
}

// send is g's row whole, or its sign of life, as Round says, a message each.
func (s *Sender) send(ctx context.Context, now time.Time, g spec.AgentSight) error {
	row, sign, due := s.due(now, g)
	if !due {
		return nil
	}
	if sign {
		err := s.Rows.SeeAgent(ctx, s.Project, s.Machine, g.Agent, now)
		if err == nil {
			s.sent[g.Agent] = row
		}
		if !errors.Is(err, spec.ErrNoAgentState) {
			return err
		}
		row = s.whole(now, g)
	}
	if err := s.Rows.PutAgentState(ctx, row); err != nil {
		return err
	}
	s.sent[g.Agent] = row
	return nil
}

// SentAs is the machine s sends its rows as.
func (s *Sender) SentAs() string { return s.Machine }

// New is the Sender of project's rows on this machine through rows: the
// fleet's Orchestrator speaking the socket's contract, and a running
// agent's sign of life sent once a minute.
func New(rows spec.EngineRows, project string) *Sender {
	return &Sender{Rows: rows, Project: project, Machine: Machine(), Protocol: spec.ContractVersion, Every: time.Minute}
}

// LocalMachine names this machine, as its ledger chain does: the binary's
// wiring, event.LocalMachine in skein. A build that wires none, a test, has
// "local", the name a machine whose own can't be read goes under.
var LocalMachine func() string //nolint:gochecknoglobals // the binary's wiring

// Machine is the name this machine's rows and given copies go under, the
// one its ledger chain has.
func Machine() string {
	if LocalMachine == nil {
		return "local"
	}
	return LocalMachine()
}

// round sends what Round sends of sights in one message through rows.
func (s *Sender) round(ctx context.Context, rows spec.RoundRows, now time.Time, sights []spec.AgentSight) error {
	r := spec.AgentRound{Project: s.Project, Machine: s.Machine}
	for _, g := range sights {
		row, sign, due := s.due(now, g)
		switch {
		case !due:
		case sign:
			r.Seen = append(r.Seen, row)
		default:
			r.Rows = append(r.Rows, row)
		}
	}
	if len(r.Rows)+len(r.Seen) == 0 {
		return nil
	}
	if err := rows.PutAgentRound(ctx, r); err != nil {
		return err
	}
	for _, row := range append(r.Rows, r.Seen...) {
		s.sent[row.Agent] = row
	}
	return nil
}
