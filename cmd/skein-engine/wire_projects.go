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

func init() { wireProjects() } //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)

func wireProjects() {
	spec.RegisterProjectRows(func(state string) spec.ProjectRows { return engineclient.AtSocket(state) })
}

// inProcess is databases whose machine's database, once it opens, is the
// registry the Engine's own code reads for its state folder, with the upkeep
// of the databases' files beside it.
type inProcess struct {
	databases
	upkeeper
}

// Machine opens the machine's database and holds its registry of projects
// as the one under the Engine's state folder (spec.HoldProjectRows), the
// door's way left behind; a database opened again holds in its place.
// Another state folder's registry is what the build wired, and the Engine's
// run lets its own go as it ends (letGo).
func (b inProcess) Machine(ctx context.Context) (process.MachineDatabase, error) {
	m, err := b.databases.Machine(ctx)
	if err == nil {
		spec.HoldProjectRows(b.dirs.State, m)
	}
	return m, err
}

// letGo is the Engine's run ending: its state folder's registry is the
// build's way again, never a database it closed.
func (b inProcess) letGo() { spec.LetGoProjectRows(b.dirs.State) }
