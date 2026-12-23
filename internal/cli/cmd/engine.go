package cmd

// The Engine, one per user on a machine: the one login unit runs
// skein-engine, beside this skein, never from PATH, which runs a loop for
// each fleet it owns, that fleet's rounds and Commands (FleetLoop), each
// ending alone, so a fault in one fleet's ends no other's; the Engine runs it
// again after a pause while the fleet is listed, and the service manager
// brings the Engine itself back after a crash.

import (
	"context"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// Engine is the Engine's list of fleets, as cmd/skein wires it.
var Engine spec.Engine //nolint:gochecknoglobals // the binary's wiring, as Service

// engineFleetVar names the fleet whose worker a process is, in the
// environment the Engine gives it: underService reads it.
const engineFleetVar = "SKEIN_ENGINE_FLEET"

// fleets is the list of fleets handed to the Engine in d's state folder.
func fleets(d paths.Dirs) (spec.FleetList, error) {
	if Engine.List == nil {
		return nil, fmt.Errorf("this binary has no Engine wired in")
	}
	if d.State == "" {
		return nil, fmt.Errorf("skein's state folder is not known, where the Engine keeps its list of fleets")
	}
	return Engine.List(d.State), nil
}

// handOver has the Engine own f, where it does not own it as f is. An agent's
// start leaves a fleet owned from the same roster with the settings it was
// owned with. 0 when it is owned.
func handOver(ctx context.Context, list spec.FleetList, f spec.Fleet) int {
	have, err := list.Read(ctx)
	if err != nil {
		return ownFailed(f.Name, err)
	}
	if slices.ContainsFunc(have, func(h spec.Fleet) bool {
		return f.Same(h) || agentEnv() != "" && h.Name == f.Name && h.File == f.File
	}) {
		return 0
	}
	if _, err := list.Hand(ctx, f); err != nil {
		return ownFailed(f.Name, err)
	}
	return 0
}

// handAgain hands f, listed already, to the Engine again where its worker is
// held after too many ends, which starts it; 0 where it is not held. Only a
// person's: an agent's is refused, so a fleet that keeps crashing stays
// stopped until a person has looked. One that starts again by itself, once
// what its last loop began has ended, is said and left.
func handAgain(ctx context.Context, state string, list spec.FleetList, f spec.Fleet) int {
	k, err := heldKeeping(ctx, state, f.Name)
	switch {
	case err != nil:
		con.Info("%s", con.Attn("whether "+f.Name+"'s worker is held could not be read: "+err.Error()))
		return 0
	case k == nil:
		return 0
	case k.Acting: // a second loop beside the act would do it twice
		con.Info("%s", con.Attn(f.Name+"'s worker is "+statusread.HeldWords(*k)+", and starts again by itself then"))
		return 0
	case agentEnv() != "":
		return ending.As(ending.Refused, ui.End(ui.Refused(f.Name+"'s worker was not started: "+statusread.HeldWords(*k)+", and only a person starts it again: "+upLine())))
	}
	con.Change("start %s's worker again  %s; its ends are counted anew", f.Name, statusread.HeldWords(*k))
	if con.DryRun() {
		return 0
	}
	if _, err := list.Hand(ctx, f); err != nil {
		return ui.Die("could not hand %s to the Engine again: %v", f.Name, err)
	}
	return 0
}

// heldKeeping is fleet's keeping state where the running Engine of the folder
// state holds its worker, nil where it does not, or where no Engine runs.
func heldKeeping(ctx context.Context, state, fleet string) (*spec.Keeping, error) {
	if EngineLooks == nil || state == "" {
		return nil, nil //nolint:nilnil // no Engine holds nothing
	}
	all, err := EngineLooks(state).Keeping(ctx)
	if engine.IsDown(err) {
		return nil, nil //nolint:nilnil // as above
	}
	if err != nil {
		return nil, err
	}
	for _, k := range all {
		if k.Fleet == fleet && k.State == spec.KeepingHeld {
			return &k, nil
		}
	}
	return nil, nil //nolint:nilnil // it is not held
}
