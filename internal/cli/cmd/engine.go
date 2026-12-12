package cmd

// The Engine, one per user on a machine: the one login unit runs
// skein-engine, beside this skein, never from PATH, which runs a worker for
// each fleet it owns. Each worker is that fleet's rounds, skein engine
// worker --apply --fleet on its roster (EngineWorker), in a process of its
// own, so a fault in one fleet's ends no other's; the Engine runs it again
// after a pause while the fleet is listed, and the service manager brings
// the Engine itself back after a crash.

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/app/engine"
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

// configHomeLine says which runtime config home the fleet's worker, handed
// env, runs with. The Engine outlives the shell that handed the fleet over, so a
// shell on another config home is said where the fleet is handed, never
// passed on unseen (#206).
func configHomeLine(env map[string]string) string {
	if v := env[spec.ConfigDirVar]; v != "" {
		return "the fleet's worker runs with " + spec.ConfigDirVar + "=" + v
	}
	return "the fleet's worker runs with the default config home"
}

// handOver lists f with the Engine, said with the config home its watch
// runs with, where it is not listed so already. 0 when it is listed.
func handOver(ctx context.Context, list spec.FleetList, f spec.Fleet, ready func() error) int {
	listed, err := engine.ListedOnceReady(ctx, list, f, con.DryRun(), ready)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not hand %s to the Engine: %v", f.Name, err))
	}
	if listed {
		return 0
	}
	con.Change("hand %s to the Engine  its worker runs %s's watch, and again if it dies", f.Name, f.Name)
	con.Info("%s", con.Note(configHomeLine(f.Env)))
	if con.DryRun() {
		return 0
	}
	if _, err := list.Hand(ctx, f); err != nil {
		return ui.Die("could not hand %s to the Engine: %v", f.Name, err)
	}
	return 0
}
