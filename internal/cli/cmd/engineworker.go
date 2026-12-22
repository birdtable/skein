package cmd

// The Engine's worker for one fleet: skein engine worker, which EngineRun
// starts in a process of its own for each fleet handed to it, and for each a
// command reached, with that fleet's environment, so a fault or a slow step
// in one fleet's rounds stays in its process.

import (
	"context"
	"path/filepath"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineWorkerOptions are engine worker's flags: the fleet's roster by its
// full path, and the file its rounds' lines go to.
type EngineWorkerOptions struct{ Fleet, Log string }

// EngineWorker is skein engine worker: the fleet's Commands, each answered,
// and while the Engine keeps the fleet its rounds, a round now and one on
// each trigger, each planned and applied in the fleet's turn (loop.Turn),
// until ctx ends, as a stop's signal ends it: the Engine sends one to end
// it. A fleet nobody handed over gets no round of its own (R1). It applies,
// so it runs with --apply, as the Engine starts it; without, it plans
// nothing and says so (workerFleet).
func EngineWorker(ctx context.Context, _ paths.Dirs, o EngineWorkerOptions) int {
	fl, code := workerFleet(o) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if fl == nil {
		return code
	}
	cost := workerRounds(fl)
	fl.WatchLog, fl.Rows = o.Log, workerRows(ctx, fl, cost)
	return withCommands(ctx, fl, o.Fleet, cost, func(ctx context.Context) int { return watchMeasured(ctx, fl, cost) })
}

// workerFleet is the fleet o's worker runs, opened, or the code it ends on:
// refused without --apply, or with a roster not by its full path.
func workerFleet(o EngineWorkerOptions) (*crew, int) {
	if con.DryRun() {
		return nil, ending.As(ending.Usage, ui.Die("the Engine's worker applies each round's plan, so it runs with --apply, as the Engine starts it; %s shows one round's plan", names.Expand(names.Tool+" {up}")))
	}
	if o.Fleet == "" || !filepath.IsAbs(o.Fleet) {
		return nil, ending.As(ending.Usage, ui.Die("--fleet is the fleet's skein.toml by its full path, not %q", o.Fleet))
	}
	return startFleet(rootCtx(), o.Fleet)
}
