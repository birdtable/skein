package main

// The machine's registry of projects, as the Engine's own code reads it:
// from the machine database's writer, in process, once the Engine has
// opened it, which keeps the registry in memory until a write moves it. A
// hook call's lookup then reads no socket record, makes no request to the
// Engine's own door and runs no statement. Before the database opens, the
// door is the way, as for any other process.

import (
	"context"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	spec.RegisterProjectRows(func(state string) spec.ProjectRows { return engineclient.AtSocket(state) })
}

// inProcess is databases whose machine's database, each time it opens,
// becomes the registry the Engine's own code reads.
type inProcess struct{ databases }

// Machine opens the machine's database and wires its registry of projects
// as the build's (spec.RegisterProjectRows), the door's way left behind.
func (b inProcess) Machine(ctx context.Context) (process.MachineDatabase, error) {
	m, err := b.databases.Machine(ctx)
	if err == nil {
		spec.RegisterProjectRows(func(string) spec.ProjectRows { return m })
	}
	return m, err
}
