// Package agentstate is the Host's keeping of agent_state for the agents on
// its machine: the state each one is in (running, parked or stopped), its
// session and launcher, since when, when it was last seen alive, and when to
// wake it. A Keeper writes only the rows of its own machine, into the
// fleet's database through the Table it is handed, the fleet's one writer.
// It decides nothing about what an agent should do: it records what the
// Host did and saw.
package agentstate

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Table is a fleet's agent_state rows, as the fleet's writer keeps them.
type Table interface {
	// PutAgentState writes a row whole, replacing its project and agent's.
	PutAgentState(ctx context.Context, a spec.AgentState) error
	// SeeAgent moves an agent's last seen time forward to at, on machine,
	// and is spec.ErrNoAgentState when it has no row there.
	SeeAgent(ctx context.Context, project, machine, agent string, at time.Time) error
	// AgentStates are project's rows, by agent.
	AgentStates(ctx context.Context, project string) ([]spec.AgentState, error)
}

// A Keeper keeps agent_state for the agents of one fleet that one machine
// hosts.
type Keeper struct {
	Table   Table
	Project string
	Machine string
}

// Started records that agent runs on the Keeper's machine from at, in
// session through launcher: running since at, seen at at, with no wake.
func (k Keeper) Started(ctx context.Context, agent, launcher, session string, at time.Time) error {
	return k.Table.PutAgentState(ctx, spec.AgentState{Project: k.Project, Agent: agent, Machine: k.Machine,
		State: spec.AgentRunning, Session: session, Launcher: launcher, Since: at, Seen: at})
}

// Seen is agent's sign of life at at.
func (k Keeper) Seen(ctx context.Context, agent string, at time.Time) error {
	return k.Table.SeeAgent(ctx, k.Project, k.Machine, agent, at)
}

// Parked records that agent was parked at at, its session kept for the
// next start to resume, to be woken at wake (zero for no wake).
func (k Keeper) Parked(ctx context.Context, agent string, at, wake time.Time) error {
	return k.change(ctx, agent, func(a *spec.AgentState) {
		a.State, a.Since, a.Wake = spec.AgentParked, at, wake
	})
}

// Stopped records that agent stopped at at: no session and no wake.
func (k Keeper) Stopped(ctx context.Context, agent string, at time.Time) error {
	return k.change(ctx, agent, func(a *spec.AgentState) {
		a.State, a.Since, a.Session, a.Wake = spec.AgentStopped, at, "", time.Time{}
	})
}

// Quiet are the running agents of the Keeper's machine not seen alive for
// longer than after at now, by agent: the ones to check against the
// runtime's own records and the process table.
func (k Keeper) Quiet(ctx context.Context, now time.Time, after time.Duration) ([]spec.AgentState, error) {
	all, err := k.Table.AgentStates(ctx, k.Project)
	if err != nil {
		return nil, err
	}
	var out []spec.AgentState
	for _, a := range all {
		if a.Machine == k.Machine && a.State == spec.AgentRunning && now.Sub(a.Seen) > after {
			out = append(out, a)
		}
	}
	return out, nil
}

// change writes agent's row on the Keeper's machine again with f applied,
// and is spec.ErrNoAgentState when it has none there.
func (k Keeper) change(ctx context.Context, agent string, f func(*spec.AgentState)) error {
	all, err := k.Table.AgentStates(ctx, k.Project)
	if err != nil {
		return err
	}
	for _, a := range all {
		if a.Agent == agent && a.Machine == k.Machine {
			f(&a)
			return k.Table.PutAgentState(ctx, a)
		}
	}
	return fmt.Errorf("%s on %s: %w", agent, k.Machine, spec.ErrNoAgentState)
}
