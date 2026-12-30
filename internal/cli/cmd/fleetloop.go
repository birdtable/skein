package cmd

// One fleet's loop inside the Engine: its Commands, each answered, and its
// rounds, in the fleet's own environment, beside every other fleet's.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// OwnCPU reads this process's own CPU time, user and system; nil, as in a
// build that wires none, leaves a round's CPU unread.
var OwnCPU func() (time.Duration, error) //nolint:gochecknoglobals // the binary's wiring, as EngineRows

// LoopRounds is what the rounds and the Commands of fleet's loop are measured
// into: made, or what the Engine kept of a loop of the fleet that ended, by
// which it says their cost and knows whether anything still needs it. nil, as
// in a test that sets none, measures none.
var LoopRounds func(fleet string, made *engine.Rounds) *engine.Rounds //nolint:gochecknoglobals // the binary's wiring, as EngineRows

// FleetLoop is f's loop in the Engine's process (spec.Workers.Loop): the
// fleet's Commands, each answered, and while the Engine keeps the fleet its
// rounds, a round now and one on each trigger, each planned and applied in the
// fleet's turn (loop.Turn), in the environment ctx carries, until ctx ends. A
// fleet nobody handed over gets no round of its own (R1). Its rounds' lines go
// to the fleet's own log (Lines). Its rounds' times and steps are its own, and
// what they count of the process, its CPU and its allocations among them, is
// every fleet's (LoopRounds). It returns nil once ctx ended, and otherwise why
// the loop did not run on.
func FleetLoop(ctx context.Context, f spec.Fleet) error {
	fl, err := loopFleet(ctx, f)
	if err != nil {
		return err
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
		cost = LoopRounds(fl.Roster.Project, loopCost(fl))
	}
	fl.Rows = loopRows(fl)
	defer statusread.ForgetSplit(fl.Dirs, fl.Roster.Project) // the day of events its rounds kept
	code := withCommands(ctx, fl, f.File, cost, func(ctx context.Context) int { return watchMeasured(ctx, fl, cost) })
	if ctx.Err() == nil {
		return fmt.Errorf("its loop ended by itself: exit %d", code)
	}
	return nil
}

// loopFleet is f's fleet, opened: refused in a session that applies nothing,
// or with a roster not by its full path.
func loopFleet(ctx context.Context, f spec.Fleet) (*crew, error) {
	if con.DryRun() {
		return nil, errors.New("a fleet's loop applies each round's plan, and this session applies none")
	}
	if !filepath.IsAbs(f.File) {
		return nil, fmt.Errorf("a fleet's loop takes its skein.toml by its full path, not %q", f.File)
	}
	fl, code := startFleet(ctx, f.File)
	if fl == nil {
		return nil, fmt.Errorf("the fleet at %s could not be opened: exit %d", f.File, code)
	}
	return fl, nil
}

// loopCost is what measures the cost of the rounds of fl's loop.
func loopCost(fl *crew) *engine.Rounds {
	return &engine.Rounds{CPU: OwnCPU, Now: fl.Now, Asked: func() engine.Asked {
		asks, lines := ledger.Asked()
		return engine.Asked{Asks: asks, Lines: lines}
	}}
}
