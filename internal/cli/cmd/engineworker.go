package cmd

// The Engine's worker for one fleet: skein engine worker, which EngineRun
// starts in a process of its own for each fleet handed to it, with that
// fleet's environment, so a fault or a slow step in one fleet's rounds
// stays in its process.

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
type EngineWorkerOptions struct {
	Fleet string
	Log   string
}

// EngineWorker is skein engine worker: the fleet's rounds, a round now and
// one on each trigger, each planned and applied, under the fleet's watch
// lock, until ctx ends, as a stop's signal ends it: the Engine sends one
// to end it. It applies, so it runs with --apply, as the Engine starts it;
// without, it plans nothing and says so.
func EngineWorker(ctx context.Context, _ paths.Dirs, o EngineWorkerOptions) int {
	if con.DryRun() {
		return ending.As(ending.Usage, ui.Die("the Engine's worker applies each round's plan, so it runs with --apply, as the Engine starts it; %s shows one round's plan", names.Expand(names.Tool+" {up}")))
	}
	if o.Fleet == "" || !filepath.IsAbs(o.Fleet) {
		return ending.As(ending.Usage, ui.Die("--fleet is the fleet's skein.toml by its full path, not %q", o.Fleet))
	}
	fl, code := openFleetOn(o.Fleet, "")
	if fl == nil {
		return code
	}
	fl.WatchLog, fl.Rows = o.Log, workerRows(fl)
	return watchFleet(withCommands(ctx, fl, o.Fleet), fl)
}
