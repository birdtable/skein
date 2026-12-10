package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineTellMemory tells the Engine's socket in a state folder a worker's Go
// memory; nil tells none, as in a test that sets none.
var EngineTellMemory func(state string) func(context.Context, spec.EngineWorkerMemory) error //nolint:gochecknoglobals // the binary's wiring, as EngineRows

// rowsAndMemory is the sender of fl's rows, with the worker's Go memory told
// beside them.
func rowsAndMemory(ctx context.Context, fl *crew) loop.RowSender {
	if EngineTellMemory != nil {
		engine.TellMemory(ctx, EngineTellMemory(fl.Dirs.State))
	}
	return agentrows.New(EngineRows(fl.Dirs.State), fl.Roster.Project)
}
