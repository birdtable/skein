package main

// The machine's room, job runs, events and database sizes as this process's
// own code reaches them: from the machine's database it holds open
// (inprocess.go), never over its own socket. Another state folder's are its
// Engine's, reached over its socket.

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/cmd/internal/wire"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/facts/clirun"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var (
	_ spec.MachineRoom        = (*ownRows)(nil)
	_ spec.JobHistory         = (*ownRows)(nil)
	_ spec.MachineEvents      = (*ownRows)(nil)
	_ spec.DatabaseSizeReader = (*ownRows)(nil)
)

// handMachine gives r the way to what the machine's database keeps.
func (r *ownRows) handMachine(m process.Machine) { r.kept.Store(&m) }

// machinePart is the part of the machine's database open gives; before it is
// handed over the Engine is not up yet.
func machinePart[P any](r *ownRows, open func(process.Machine) (P, error)) (p P, err error) {
	m := r.kept.Load()
	if m == nil {
		return p, fmt.Errorf("the machine's database is not open yet: %w", spec.ErrEngineDown)
	}
	return open(*m)
}

// wireMachine is the way to the machine's rows for the state folder state,
// in place of the socket the two programs' shared wiring gives. It returns a
// function that puts back what was wired before.
func wireMachine(r *ownRows, state string) func() {
	room, sizes, history := cmd.EngineRoom, cmd.EngineSizes, cmd.EngineJobHistory
	cmd.EngineRoom = func(at string) spec.MachineRoom {
		if at == state {
			return r
		}
		return engineclient.AtSocket(at)
	}
	cmd.EngineSizes = func(at string) func(context.Context, time.Time) ([]spec.DatabaseSize, error) {
		from := spec.DatabaseSizeReader(r)
		if at != state {
			from = engineclient.AtSocket(at)
		}
		return func(ctx context.Context, since time.Time) ([]spec.DatabaseSize, error) {
			return from.DatabaseSizes(ctx, event.LocalMachine(), since)
		}
	}
	cmd.EngineJobHistory = func(at string) spec.JobHistory {
		if at == state {
			return r
		}
		return engineclient.AtSocket(at)
	}
	events := wire.MachineRecordTo(r)
	runs := clirun.Wire(func(at string) spec.MachineEvents {
		if at == state {
			return r
		}
		return engineclient.HookAt(at)
	})
	return func() {
		cmd.EngineRoom, cmd.EngineSizes, cmd.EngineJobHistory = room, sizes, history
		events()
		runs()
	}
}

// HoldRoom is spec.MachineRoom's.
func (r *ownRows) HoldRoom(ctx context.Context, h spec.RoomHolding) error {
	p, err := machinePart(r, process.Machine.Room)
	if err != nil {
		return err
	}
	return p.HoldRoom(ctx, h)
}

// ReleaseRoom is spec.MachineRoom's.
func (r *ownRows) ReleaseRoom(ctx context.Context, machine, resource, holder string) error {
	p, err := machinePart(r, process.Machine.Room)
	if err != nil {
		return err
	}
	return p.ReleaseRoom(ctx, machine, resource, holder)
}

// RoomHeld is spec.MachineRoom's.
func (r *ownRows) RoomHeld(ctx context.Context, machine string) ([]spec.RoomHolding, error) {
	p, err := machinePart(r, process.Machine.Room)
	if err != nil {
		return nil, err
	}
	return p.RoomHeld(ctx, machine)
}

// KeepJobRun is spec.JobHistory's.
func (r *ownRows) KeepJobRun(ctx context.Context, run spec.JobRun, before time.Time) error {
	p, err := machinePart(r, process.Machine.JobHistory)
	if err != nil {
		return err
	}
	return p.KeepJobRun(ctx, run, before)
}

// JobRuns is spec.JobHistory's.
func (r *ownRows) JobRuns(ctx context.Context, ask spec.JobRunsAsk) ([]spec.JobRun, error) {
	p, err := machinePart(r, process.Machine.JobHistory)
	if err != nil {
		return nil, err
	}
	return p.JobRuns(ctx, ask)
}

// JobPeaks is spec.JobHistory's.
func (r *ownRows) JobPeaks(ctx context.Context, ask spec.JobPeaksAsk) ([]spec.JobPeak, error) {
	p, err := machinePart(r, process.Machine.JobHistory)
	if err != nil {
		return nil, err
	}
	return p.JobPeaks(ctx, ask)
}

// LastProof is spec.JobHistory's.
func (r *ownRows) LastProof(ctx context.Context, ask spec.JobProofAsk) (spec.JobRun, bool, error) {
	p, err := machinePart(r, process.Machine.JobHistory)
	if err != nil {
		return spec.JobRun{}, false, err
	}
	return p.LastProof(ctx, ask)
}

// PutMachineEvents is spec.MachineEvents'.
func (r *ownRows) PutMachineEvents(ctx context.Context, events []spec.SpoolEvent) error {
	p, err := machinePart(r, process.Machine.MachineEvents)
	if err != nil {
		return err
	}
	return p.PutMachineEvents(ctx, events)
}

// DatabaseSizes is spec.DatabaseSizeReader's.
func (r *ownRows) DatabaseSizes(ctx context.Context, machine string, since time.Time) ([]spec.DatabaseSize, error) {
	p, err := machinePart(r, process.Machine.Sizes)
	if err != nil {
		return nil, err
	}
	return p.DatabaseSizes(ctx, machine, since)
}
