package cmd

// skein engine, with no subcommand: the Engine's state in plain words (app/engine's
// Look). It only reads and starts nothing, and with the Engine down it
// prints one line and ends not ready.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineLooks reads the running Engine's own run and its fleets' keeping
// state, which cmd/skein wires.
var EngineLooks func(state string) spec.EngineLook //nolint:gochecknoglobals // wired by cmd/skein

// engineLookClock is the time the block is read at; a test sets it.
var engineLookClock = time.Now //nolint:gochecknoglobals // a test's clock

// EngineLookRun prints the Engine's state: 0 where it answered, not ready
// where it is down, failed where the answer could not be read.
func EngineLookRun(ctx context.Context, d paths.Dirs, asJSON bool) int {
	if EngineLooks == nil || d.State == "" {
		return ending.As(ending.Failed, ui.Die("this skein can't read the Engine: it has no reader of it, or no state folder"))
	}
	got, err := engine.Look(ctx, EngineLooks(d.State), engineLookClock)
	switch {
	case engine.IsDown(err):
		con.Log("%s", engine.DownLine)
		return ending.Code(ending.NotReady)
	case err != nil:
		return ending.As(ending.Failed, ui.Die("the Engine's own run could not be read: %v", err))
	}
	got.SafetyRound = safetyWords(d)
	if asJSON {
		return printJSON(got)
	}
	for _, l := range got.Lines() {
		con.Log("%s", l)
	}
	return 0
}

// safetyWords is machine.toml's [engine] safety_round as skein engine says
// it, "" where machine.toml can't be read.
func safetyWords(d paths.Dirs) string {
	c, err := thisMachineConfig(d)
	if err != nil {
		return ""
	}
	every, set := c.Engine.SafetyRounds()
	switch {
	case every == 0:
		return "off: engine.safety_round in machine.toml; the rounds run only on what the Engine is told"
	case !set:
		return "every " + every.String() + " unless the roster's [sweep] every says otherwise; engine.safety_round in machine.toml sets it, off turns it off"
	}
	return "every " + every.String() + ": engine.safety_round in machine.toml"
}
