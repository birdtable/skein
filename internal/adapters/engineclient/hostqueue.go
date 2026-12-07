package engineclient

// The starts a Host holds, sent to the socket: spec.HostQueue's rows and
// spec.HeldQueue's queue rows of them, each call one request.

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.EngineHostQueue = Client{}

// HoldStart is spec.HostQueue's, as the engine's one writer commits it.
func (c Client) HoldStart(ctx context.Context, q spec.HostQueued) error {
	return c.write(ctx, spec.EngineHoldStartPath, spec.HoldStartOf(q))
}

// HeldStarts is spec.HostQueue's: the starts held on machine, the oldest
// first, as the engine has committed them.
func (c Client) HeldStarts(ctx context.Context, project, machine string) ([]spec.HostQueued, error) {
	var got spec.EngineHeld
	err := c.ask(ctx, spec.EngineHeldStartsPath, spec.EngineHeldStarts{Contract: spec.ContractVersion, Project: project, Machine: machine}, &got)
	if err == nil {
		err = contract(got.Contract)
	}
	if err != nil {
		return nil, err
	}
	var out []spec.HostQueued
	for _, s := range got.Starts {
		out = append(out, s.Row())
	}
	return out, nil
}

// DropStart is spec.HostQueue's.
func (c Client) DropStart(ctx context.Context, project, machine, agent string) error {
	return c.write(ctx, spec.EngineDropStartPath, spec.EngineDropStart{Contract: spec.ContractVersion, Project: project,
		Machine: machine, Agent: agent})
}

// HoldQueued is spec.HeldQueue's.
func (c Client) HoldQueued(ctx context.Context, project, agent, machine string) error {
	return c.write(ctx, spec.EngineHoldQueuedPath, spec.EngineHoldQueued{Contract: spec.ContractVersion, Project: project,
		Agent: agent, Machine: machine})
}

// DoneQueued is spec.HeldQueue's.
func (c Client) DoneQueued(ctx context.Context, project, agent string) error {
	return c.write(ctx, spec.EngineDoneQueuedPath, spec.EngineDoneQueued{Contract: spec.ContractVersion, Project: project, Agent: agent})
}
