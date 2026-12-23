package cmd

// The Engine's worker for one fleet: skein engine worker, which EngineRun
// starts in a process of its own for each fleet handed to it, and for each a
// command reached, with that fleet's environment, so a fault or a slow step
// in one fleet's rounds stays in its process.

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineWorkerOptions are engine worker's flags: the fleet's roster by its
// full path, the file its rounds' lines go to, and when the Engine stopped by
// itself where this worker is the fleet's first since, "" else (restedAt).
type EngineWorkerOptions struct{ Roster, Log, RestedAt string }

// EngineWorker is skein engine worker: the fleet's Commands, each answered,
// and while the Engine keeps the fleet its rounds, a round now and one on
// each trigger, each planned and applied in the fleet's turn (loop.Turn),
// until ctx ends, as a stop's signal ends it: the Engine sends one to end
// it. A fleet nobody handed over gets no round of its own (R1). It applies,
// so it runs with --apply, as the Engine starts it; without, it plans
// nothing and says so (workerFleet).
func EngineWorker(ctx context.Context, _ paths.Dirs, o EngineWorkerOptions) int {
	fl, code := workerFleet(ctx, o)
	if fl == nil {
		return code
	}
	if o.RestedAt != "" {
		at, err := time.Parse(time.RFC3339Nano, o.RestedAt)
		if err != nil {
			return ending.As(ending.Usage, ui.Die("--rested-at is a time, as RFC 3339 writes it, not %q", o.RestedAt))
		}
		fl.restedAt = at
	}
	cost := workerRounds(fl)
	fl.WatchLog, fl.Rows = o.Log, workerRows(ctx, fl, cost)
	return withCommands(ctx, fl, o.Roster, cost, func(ctx context.Context) int { return watchMeasured(ctx, fl, cost) })
}

// LoopRounds is what the rounds and the Commands of fleet's loop inside the
// Engine are measured into: made, or what the Engine kept of a loop of the
// fleet that ended, by which it says their cost and knows whether anything
// still needs it. nil, as in skein's own process, where a worker tells its
// rounds at the door, measures none.
var LoopRounds func(fleet string, made *engine.Rounds) *engine.Rounds //nolint:gochecknoglobals // the binary's wiring, as EngineRows

// FleetLoop is f's worker inside the Engine's own process
// (spec.Workers.Inside): EngineWorker's Commands and rounds, in the
// environment ctx carries, until ctx ends. It writes no log of its own, its
// rounds' lines being their fleet's session's (Lines), and neither holds nor
// tells the process's Go memory, which is every fleet's. Its rounds' times
// and steps are its own, and what they count of the process, its CPU and its
// allocations among them, is every fleet's (LoopRounds). It returns nil once
// ctx ended, and otherwise why the loop did not run on.
func FleetLoop(ctx context.Context, f spec.Fleet) error {
	fl, code := workerFleet(ctx, EngineWorkerOptions{Roster: f.File})
	if fl == nil {
		return fmt.Errorf("the fleet at %s could not be opened: exit %d", f.File, code)
	}
	e, err := environ.From(ctx)
	if err != nil {
		return err
	}
	if fl.planted, err = loop.PlantedFault(e.Get(loop.PlantedFaultEnv), fl.Roster.Project); err != nil {
		return err
	}
	if fl.planted != nil {
		fl.roundLimit = loop.PlantedLimit(e.Get(loop.PlantedFaultEnv), 0)
	}
	fl.restedAt = f.RestedAt
	var cost *engine.Rounds
	if LoopRounds != nil {
		cost = LoopRounds(fl.Roster.Project, workerRounds(fl))
	}
	if EngineRows != nil {
		fl.Rows = agentrows.New(EngineRows(fl.Dirs.State), fl.Roster.Project)
	}
	code = withCommands(ctx, fl, f.File, cost, func(ctx context.Context) int { return watchMeasured(ctx, fl, cost) })
	if ctx.Err() == nil {
		return fmt.Errorf("its loop ended by itself: exit %d", code)
	}
	return nil
}

// workerFleet is the fleet o's worker runs, opened, or the code it ends on:
// refused without --apply, or with a roster not by its full path.
func workerFleet(ctx context.Context, o EngineWorkerOptions) (*crew, int) {
	if con.DryRun() {
		return nil, ending.As(ending.Usage, ui.Die("the Engine's worker applies each round's plan, so it runs with --apply, as the Engine starts it; %s shows one round's plan", names.Expand(names.Tool+" {up}")))
	}
	if o.Roster == "" || !filepath.IsAbs(o.Roster) {
		return nil, ending.As(ending.Usage, ui.Die("--roster is the fleet's skein.toml by its full path, not %q", o.Roster))
	}
	return startFleet(ctx, o.Roster)
}
