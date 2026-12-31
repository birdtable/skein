package main

// The rows a fleet's loop writes and reads back, as this process's own code
// reaches them (ownports.go). Each answers as the door's route does: the
// queue, the timers, the notices, the held starts, the facts and what a
// screen shows are an owned fleet's alone; an event or a session's last hook
// is read of any fleet, and one with no database has none.

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/host/door"
	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/view/read"
)

// wireFleetRows is the way to these rows under state, in place of the socket.
func wireFleetRows(rows *ownRows, state string) {
	cmd.EngineRows = func(at string) spec.EngineRows {
		if at == state {
			return rows
		}
		return engineclient.AtSocket(at)
	}
	cmd.EngineReads = func(at string) spec.EngineReads {
		if at == state {
			return rows
		}
		return engineclient.AtSocket(at)
	}
	cmd.EngineNotices = func(at string) spec.Notices {
		if at == state {
			return rows
		}
		return engineclient.AtSocket(at)
	}
	cmd.EngineHostQueue = func(at string) spec.EngineHostQueue {
		if at == state {
			return rows
		}
		return engineclient.AtSocket(at)
	}
	cmd.EngineShown = func(at string) spec.ShownAgents {
		if at == state {
			return rows
		}
		return engineclient.AtSocket(at)
	}
	cmd.EngineFacts = func(at string) spec.FactRows {
		if at == state {
			return rows
		}
		return engineclient.AtSocket(at)
	}
	read.FactRows = func(at string) spec.FactHolds {
		if at == state {
			return rows
		}
		return engineclient.AtSocket(at)
	}
}

// handOwned gives r the way to the rows of the fleets the Engine owns.
func (r *ownRows) handOwned(of func(context.Context, string) (door.Rows, error)) { r.owns.Store(&of) }

// owned is the rows of fleet, refused where the Engine does not own it.
func (r *ownRows) owned(ctx context.Context, fleet string) (door.Rows, error) {
	of := r.owns.Load()
	if of == nil {
		return nil, fmt.Errorf("%s's rows are not open yet: %w", fleet, spec.ErrEngineDown)
	}
	return (*of)(ctx, fleet)
}

// PutOrchestrator is spec.EngineRows'.
func (r *ownRows) PutOrchestrator(ctx context.Context, o spec.Orchestrator) error {
	rows, err := r.owned(ctx, o.Project)
	if err != nil {
		return err
	}
	return rows.PutOrchestrator(ctx, o)
}

// PutAgentState is spec.EngineRows'.
func (r *ownRows) PutAgentState(ctx context.Context, a spec.AgentState) error {
	rows, err := r.owned(ctx, a.Project)
	if err != nil {
		return err
	}
	return rows.PutAgentState(ctx, a)
}

// PutAgentRound is spec.EngineRows'.
func (r *ownRows) PutAgentRound(ctx context.Context, a spec.AgentRound) error {
	rows, err := r.owned(ctx, a.Project)
	if err != nil {
		return err
	}
	return rows.PutAgentRound(ctx, a)
}

// SeeAgent is spec.EngineRows'.
func (r *ownRows) SeeAgent(ctx context.Context, project, machine, agent string, at time.Time) error {
	rows, err := r.owned(ctx, project)
	if err != nil {
		return err
	}
	return rows.SeeAgent(ctx, project, machine, agent, at)
}

// PutQueued is spec.QueueRows'.
func (r *ownRows) PutQueued(ctx context.Context, q spec.Queued) error {
	rows, err := r.owned(ctx, q.Project)
	if err != nil {
		return err
	}
	return rows.PutQueued(ctx, q)
}

// Queued is spec.QueueRows'.
func (r *ownRows) Queued(ctx context.Context, project string) ([]spec.Queued, error) {
	rows, err := r.owned(ctx, project)
	if err != nil {
		return nil, err
	}
	return rows.Queued(ctx, project)
}

// PutTimer is spec.EngineRows'.
func (r *ownRows) PutTimer(ctx context.Context, t spec.Timer) error {
	rows, err := r.owned(ctx, t.Project)
	if err != nil {
		return err
	}
	return rows.PutTimer(ctx, t)
}

// AgentStates is spec.EngineReads'.
func (r *ownRows) AgentStates(ctx context.Context, project string) ([]spec.AgentState, error) {
	rows, err := r.owned(ctx, project)
	if err != nil {
		return nil, err
	}
	return rows.AgentStates(ctx, project)
}

// AddNotice is spec.Notices'.
func (r *ownRows) AddNotice(ctx context.Context, n spec.Notice) error {
	rows, err := r.owned(ctx, n.Project)
	if err != nil {
		return err
	}
	return rows.AddNotice(ctx, n)
}

// PutNotice is spec.Notices'.
func (r *ownRows) PutNotice(ctx context.Context, n spec.Notice) error {
	rows, err := r.owned(ctx, n.Project)
	if err != nil {
		return err
	}
	return rows.PutNotice(ctx, n)
}

// OpenNotices is spec.Notices'.
func (r *ownRows) OpenNotices(ctx context.Context, project string) ([]spec.Notice, error) {
	rows, err := r.owned(ctx, project)
	if err != nil {
		return nil, err
	}
	return rows.OpenNotices(ctx, project)
}

// HoldStart is spec.HostQueue's.
func (r *ownRows) HoldStart(ctx context.Context, q spec.HostQueued) error {
	rows, err := r.owned(ctx, q.Project)
	if err != nil {
		return err
	}
	return rows.HoldStart(ctx, q)
}

// DropStart is spec.HostQueue's.
func (r *ownRows) DropStart(ctx context.Context, project, machine, agent string) error {
	rows, err := r.owned(ctx, project)
	if err != nil {
		return err
	}
	return rows.DropStart(ctx, project, machine, agent)
}

// HeldStarts is spec.HostQueue's.
func (r *ownRows) HeldStarts(ctx context.Context, project, machine string) ([]spec.HostQueued, error) {
	rows, err := r.owned(ctx, project)
	if err != nil {
		return nil, err
	}
	return rows.HeldStarts(ctx, project, machine)
}

// HoldQueued is spec.HeldQueue's.
func (r *ownRows) HoldQueued(ctx context.Context, project, agent, machine string) error {
	rows, err := r.owned(ctx, project)
	if err != nil {
		return err
	}
	return rows.HoldQueued(ctx, project, agent, machine)
}

// DoneQueued is spec.HeldQueue's.
func (r *ownRows) DoneQueued(ctx context.Context, project, agent string) error {
	rows, err := r.owned(ctx, project)
	if err != nil {
		return err
	}
	return rows.DoneQueued(ctx, project, agent)
}

// ShowAgents is spec.ShownAgents'.
func (r *ownRows) ShowAgents(ctx context.Context, project string, shown []spec.AgentShown) error {
	rows, err := r.owned(ctx, project)
	if err != nil {
		return err
	}
	return rows.ShowAgents(ctx, project, shown)
}

// AgentsShown is spec.ShownAgents'.
func (r *ownRows) AgentsShown(ctx context.Context, project string) ([]spec.AgentShown, error) {
	rows, err := r.owned(ctx, project)
	if err != nil {
		return nil, err
	}
	return rows.AgentsShown(ctx, project)
}

// DropShown is spec.ShownAgents'.
func (r *ownRows) DropShown(ctx context.Context, project string, agents []string) error {
	rows, err := r.owned(ctx, project)
	if err != nil {
		return err
	}
	return rows.DropShown(ctx, project, agents)
}

// facts is fleet's rows as they keep facts.
func (r *ownRows) facts(ctx context.Context, fleet string) (spec.FactRows, error) {
	rows, err := r.owned(ctx, fleet)
	if err != nil {
		return nil, err
	}
	f, ok := rows.(spec.FactRows)
	if !ok {
		return nil, fmt.Errorf("%w: %T", spec.ErrNoFacts, rows)
	}
	return f, nil
}

// FactsHeld is spec.FactRows'.
func (r *ownRows) FactsHeld(ctx context.Context, project string, id transcriptfact.FileID, of spec.FactRead) (transcriptfact.Held, bool, error) {
	f, err := r.facts(ctx, project)
	if err != nil {
		return transcriptfact.Held{}, false, err
	}
	return f.FactsHeld(ctx, project, id, of)
}

// PutFacts is spec.FactRows'.
func (r *ownRows) PutFacts(ctx context.Context, project string, notes []spec.FactNote, sweeps []spec.FactSweep) (spec.FactRound, error) {
	f, err := r.facts(ctx, project)
	if err != nil {
		return spec.FactRound{}, err
	}
	return f.PutFacts(ctx, project, notes, sweeps)
}

// EventsOfKind is spec.EngineReads'.
func (r *ownRows) EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) ([]spec.SpoolEvent, error) {
	rows, err := r.rows(ctx, project, false)
	if err != nil || rows == nil {
		return nil, err
	}
	return rows.EventsOfKind(ctx, project, kind, from, to)
}

// LastHooks is spec.EngineLastHooks'.
func (r *ownRows) LastHooks(ctx context.Context, q spec.LastHooksAsk) ([]spec.LastHook, error) {
	rows, err := r.rows(ctx, q.Project, false)
	if err != nil || rows == nil {
		return nil, err
	}
	return rows.LastHooks(ctx, q)
}

// Contexts is spec.EngineContexts', read from the transcripts as the door
// reads them.
func (r *ownRows) Contexts(ctx context.Context, q spec.ContextsAsk) ([]spec.ContextReading, error) {
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return nil, err
	}
	return door.ContextsOf(ctx, rd, q), nil
}
