package cmd

// skein engine stop and restart: a person's end of the Engine, as a machine
// Command the Engine applies to itself, so it exits cleanly and the service
// manager leaves it stopped. restart then starts it as engine start does. Each shows the fleets and agents it touches and does
// nothing without --apply (R1). An agent is refused.

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// How long an Engine told to stop is waited for, past what it gives a worker
// that is still ending.
const engineStopWait = 10 * time.Second

// What a down Engine does to an agent: its hook refuses an unanswered call.
const toolCallsRefused = "every agent's tool call is refused"

// EngineStop stops the running Engine, where park its agents first.
func EngineStop(ctx context.Context, d paths.Dirs, park bool) int {
	return engineStop(ctx, d, os.Getenv("SKEIN_AGENT"), false, park) //nolint:forbidigo // who runs the command: skein sets SKEIN_AGENT in every session it starts
}

// EngineRestart stops the running Engine and starts it again.
func EngineRestart(ctx context.Context, d paths.Dirs) int {
	return engineStop(ctx, d, os.Getenv("SKEIN_AGENT"), true, false) //nolint:forbidigo // who runs the command: skein sets SKEIN_AGENT in every session it starts
}

// engineStop is EngineStop, and EngineRestart where again, with who, the
// command's SKEIN_AGENT, read. A restart is refused before anything stops
// where the Engine's unit could not be read; with none installed it starts
// the program beside skein again (startEngine); a stop that parks
// first is refused where an agent can't be parked (parkFirst).
func engineStop(ctx context.Context, d paths.Dirs, who string, again, park bool) int {
	verb, past := "stop", "stopped"
	if again {
		verb, past = "restart", "restarted"
	}
	if who != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused("the Engine was not "+past+": "+who+" is an agent, and only a person runs the Engine")))
	}
	if EngineDoor == nil || d.State == "" {
		return ending.As(ending.Failed, ui.Die("this skein can't ask the Engine: it has no client of its socket, or no state folder"))
	}
	door := EngineDoor(d.State)
	owned, err := door.Fleets(ctx)
	switch {
	case errors.Is(err, spec.ErrEngineDown) && again:
		return engineStart(ctx, d, who)
	case errors.Is(err, spec.ErrEngineDown):
		return ui.End(ui.Done("the Engine is not running" + noneParked(park)))
	case err != nil:
		return ending.As(ending.Failed, ui.Die("the Engine could not be read: %v", err))
	}
	var label string
	if again {
		var code int
		if label, _, code = engineInstalled(ctx); code != 0 {
			return code
		}
	}
	if code := parkFirst(ctx, park, owned.Fleets); code != 0 {
		return code
	}
	con.Change("%s the Engine", verb)
	for _, f := range owned.Fleets {
		sayFleet(d, "runs", f.Name, f.File) //nolint:contextcheck // the registry bounds its own wait on the Engine
	}
	con.Info("%s", con.Note("until the Engine is up again, "+toolCallsRefused))
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing "+past, applyLine(engineStopLine(again, park))))
	}
	notBack := func() {}
	if again {
		notBack = marksRestart(d.State)
	}
	if code := stopEngine(ctx, door, owned.Fleets, d.State); code != 0 {
		notBack()
		return code
	}
	if !again {
		until := names.Expand(names.Tool + " engine {start}")
		if unitInstalled(ctx) {
			until += " or your next login"
		}
		return ui.End(ui.Done("the Engine is stopped until " + until))
	}
	code := startEngine(ctx, d, door, label, false)
	if code != 0 {
		notBack()
	}
	return code
}

// stopEngine stops the running Engine and says what it refused.
func stopEngine(ctx context.Context, door spec.EngineDoor, shown []spec.EngineFleet, state string) int {
	left := func() (spec.EngineStop, bool, error) { return spec.EngineStop{}, false, nil }
	if EngineTraces != nil {
		left = EngineTraces(state).LastStop
	}
	a, err := engine.Stop(ctx, door, shown, state, engineStopWait, engine.Workers{Left: left, Waiting: func(fleets []string, within time.Duration) {
		con.Info("%s", con.Note("waiting for "+engine.WorkersOf(fleets)+" to end, which the Engine gives up to "+within.String()))
	}})
	for _, act := range a.Actions {
		if act.Outcome != spec.EngineActionDone {
			con.Info("%s", con.Attn(act.Reason))
		}
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("%v", err))
	}
	return a.Code
}
