package cmd

// The Engine's worker for one fleet: skein engine worker, which EngineRun
// starts in a process of its own for each fleet handed to it, with that
// fleet's environment, so a fault or a slow step in one fleet's rounds
// stays in its process.

import (
	"context"
	"math"
	"runtime/debug"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// WorkerMemory is the soft limit a worker's Go memory is held to, where
// GOMEMLIMIT sets none: the collector works to it, and hands back what a
// first read of every transcript took, which a worker otherwise keeps for
// its life. Its live heap after that read is tens of MB.
const WorkerMemory = 256 << 20

// memoryLimit is the limit a worker sets, given the one the runtime has:
// GOMEMLIMIT's where it set one, else WorkerMemory.
func memoryLimit(set int64) int64 {
	if set != math.MaxInt64 {
		return set
	}
	return WorkerMemory
}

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
	debug.SetMemoryLimit(memoryLimit(debug.SetMemoryLimit(-1)))
	fl, code := workerFleet(o) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if fl == nil {
		return code
	}
	fl.WatchLog, fl.Rows = o.Log, workerRows(ctx, fl)
	return watchFleet(withCommands(ctx, fl, o.Fleet), fl)
}
