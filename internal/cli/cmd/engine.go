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
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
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

// ensureEngine installs the Engine's unit where the host holds none or it
// changed, and runs it again when project's watch is stale, as after an
// upgrade. 0 when the Engine is installed and runs.
func ensureEngine(ctx context.Context, d paths.Dirs, project string) int {
	path, unit, err := engineUnit(d)
	if err != nil {
		return unitFailed(err)
	}
	l := launchd()
	label := unit.Label
	job, err := l.State(ctx, label)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read whether %s is loaded: %v%s", label, err, noSession()))
	}
	if job.Installed && job.Path != path {
		con.Change("unload %s  loaded from %s: one Engine per user", label, ui.Name(job.Path))
		if err := l.Remove(ctx, label); err != nil {
			return ui.Die("could not boot out %s: %v", label, err)
		}
		job = spec.ServiceJob{}
	}
	changed := false
	if !l.UnitHolds(path, l.Unit(unit)) {
		changed = true
		con.Change("write %s  runs the Engine %s", ui.Name(path), engine.When(unit))
		if job.Installed {
			con.Change("unload %s  its %s changed", label, unitWord())
		}
	}
	switch why := engine.Stale(job); {
	case !job.Installed || changed:
		if code := stopLoose(ctx, d, job.Installed); code != 0 {
			return code
		}
		con.Change("load %s  at login, and now", label)
		con.Info("%s", con.Note(loginItemLine()))
		if err := l.Install(ctx, unit); err != nil {
			return ui.Die("could not load %s: %v", label, err)
		}
	case why != "":
		con.Change("kickstart %s  %s", label, why)
		if err := l.Restart(ctx, label); err != nil {
			return ui.Die("could not run %s again: %v", label, err)
		}
	default:
		con.Info("%s", con.Note(fmt.Sprintf("%s is loaded and runs, unchanged: it starts %s's worker at its next reading of its list", label, project)))
	}
	return 0
}

// downRefused is down's refusal where the Engine's list could not be read:
// with the Engine down nothing is taken off, so down fails closed.
func downRefused(err error) int {
	if errors.Is(err, spec.ErrEngineDown) {
		return ending.As(ending.Failed, ui.Die("the Engine is down: nothing taken off; start it and run %s again", names.Expand("{down}")))
	}
	return ending.As(ending.Failed, ui.Die("could not read the Engine's list: %v", err))
}

// awaitEngine is 0 once the Engine of d answers on its door, which a dry
// run does not wait for, and a failure naming why where it does not within
// spec.EngineStartWait.
func awaitEngine(ctx context.Context, d paths.Dirs) int {
	if con.DryRun() || EngineDoor == nil {
		return 0
	}
	if err := EngineDoor(d.State).Await(ctx, time.Now().Add(spec.EngineStartWait)); err != nil {
		return ending.As(ending.Failed, ui.Die("the Engine did not answer, so nothing is handed to it: %v. %s", err, reasons.StartIt()))
	}
	return 0
}

// handOver lists f with the Engine, said with the config home its watch
// runs with, where it is not listed so already. 0 when it is listed.
func handOver(ctx context.Context, list spec.FleetList, f spec.Fleet) int {
	listed, err := engine.Listed(ctx, list, f)
	if err != nil && con.DryRun() && errors.Is(err, spec.ErrEngineDown) {
		listed, err = false, nil // a dry run starts no Engine: what it would hand over is said all the same
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the Engine's list: %v", err))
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
