//go:build cgo

package main

import (
	"context"

	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/engine/store"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// hasDatabase is whether this build opens its databases: DuckDB needs cgo.
const hasDatabase = true

// databases opens the engine's databases in skein's state folder: the
// machine's and each fleet's, each through its one writer.
type databases struct{ dirs paths.Dirs }

func (b databases) Machine(ctx context.Context) (process.MachineDatabase, error) {
	return store.OpenMachineWriter(ctx, b.dirs)
}

func (b databases) Fleet(ctx context.Context, name string) (process.FleetDatabase, error) {
	return store.OpenFleetWriter(ctx, b.dirs, name)
}
