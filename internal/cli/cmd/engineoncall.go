package cmd

// The Engine's worker on call, skein engine worker --on-call: for a fleet
// the Engine does not own, its Commands answered and no round of its own,
// ended once none waits, so a start on a fleet never handed over leaves no
// rounds running behind it.

import (
	"context"
	"path/filepath"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineOnCall is fl's worker on call: its Commands answered, with the
// roster o names, until a wait for the next ends with none.
func EngineOnCall(ctx context.Context, _ paths.Dirs, o EngineWorkerOptions) int {
	fl, code := workerFleet(o) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if fl == nil {
		return code
	}
	if EngineCommands == nil {
		return ui.Die("this skein has no Engine socket to take Commands from, so a worker on call has none to answer")
	}
	enginecmd.Answer(ctx, serve(EngineCommands(fl.Dirs.State)), spec.OnCallQueue(fl.Roster.Project), commandDo(fl, o.Fleet), statusPoll, warned)
	return 0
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
	return openFleetOn(o.Fleet, "")
}

// commandDo is how fl's worker does a Command, with the roster at file.
func commandDo(fl *crew, file string) func(context.Context, spec.EngineCommand) spec.EngineApplied {
	return func(ctx context.Context, c spec.EngineCommand) spec.EngineApplied {
		if why := declined(c, fl.Dirs); why != "" {
			return spec.EngineApplied{Declined: why}
		}
		return doCommand(ctx, file, c)
	}
}

// warned is ui.Warn, as the worker's Commands say what failed.
func warned(format string, a ...any) { ui.Warn(format, a...) }
