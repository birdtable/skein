package cmd

// The Engine's worker for one fleet: skein engine worker, which EngineRun
// starts in a process of its own for each fleet handed to it, with that
// fleet's environment, so a fault or a slow step in one fleet's rounds
// stays in its process.

import (
	"context"

	"github.com/birdtable/skein/internal/app/nowline"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// EngineWorkerOptions are engine worker's flags: the fleet's roster by its
// full path, the file its rounds' lines go to, and whether it is on call.
type EngineWorkerOptions struct {
	Fleet, Log string
	OnCall     bool
}

// EngineWorker is skein engine worker: the fleet's rounds, a round now and
// one on each trigger, each planned and applied in the fleet's turn
// (loop.Turn), until ctx ends, as a stop's signal ends it: the Engine sends one
// to end it. It applies, so it runs with --apply, as the Engine starts it;
// without, it plans nothing and says so (workerFleet).
func EngineWorker(ctx context.Context, _ paths.Dirs, o EngineWorkerOptions) int {
	fl, code := workerFleet(o) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if fl == nil {
		return code
	}
	fl.WatchLog, fl.Rows = o.Log, workerRows(ctx, fl)
	ctx, served := withCommands(nowline.Writing(ctx, logNowForge(), nowRuns(fl, "", ""), warned), fl, o.Fleet)
	code = watchFleet(ctx, fl)
	served() // the rounds ended: a Command in hand answered before the process exits
	return code
}
