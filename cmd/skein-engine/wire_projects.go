package main

// The machine's registry of projects, as the Engine's own code reads it:
// from the machine database's writer, in process, once the Engine has
// opened it, which keeps the registry in memory until a write moves it. A
// hook call's lookup then reads no socket record, makes no request to the
// Engine's own door and runs no statement. Before the database opens, and
// after the Engine let it go, the registry of its own state folder is not
// read at all; another state folder's is read over its Engine's socket.

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { wireProjects("") } //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)

// wireProjects registers the way to the registry, own being the Engine's
// state folder, "" before it is read.
func wireProjects(own string) {
	spec.RegisterProjectRows(func(state string) spec.ProjectRows {
		if own != "" && state == own {
			return unopened{}
		}
		return engineclient.AtSocket(state)
	})
}

// unopened is the Engine's own registry while no database of it is open: not
// read, never empty (R5).
type unopened struct{}

var errRegistryShut = fmt.Errorf("the registry of projects is not open: %w", spec.ErrEngineDown)

func (unopened) Projects(context.Context) ([]spec.ProjectEntry, error) { return nil, errRegistryShut }

func (unopened) PutProject(context.Context, spec.ProjectEntry) error { return errRegistryShut }

func (unopened) ForgetProject(context.Context, string) (bool, error) { return false, errRegistryShut }

// inProcess is databases whose machine's database, once it opens, is the
// registry the Engine's own code reads for its state folder.
type inProcess struct {
	databases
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
