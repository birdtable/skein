package cmd

// The Engine, one per user on a machine: the one login unit runs skein
// engine run, which runs a worker for each fleet up --apply --watch handed
// it. Each worker is that fleet's rounds, skein engine worker --apply
// --fleet on its roster (EngineWorker), in a process of its own, so a fault
// in one fleet's ends no other's; the Engine runs it again after a pause
// while the fleet is listed, and the service manager brings the Engine
// itself back after a crash.

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// Engine is the Engine's host half, its list of fleets and its workers,
// as cmd/skein wires it.
var Engine spec.Engine //nolint:gochecknoglobals // the binary's wiring, as Service

// The Engine's pace: how often it reads its list again, how long a fleet's
// worker that ended waits before it runs again, and how long one being
// ended has to let its round finish before it is killed.
const (
	engineEvery = 10 * time.Second
	engineAgain = 10 * time.Second
	engineGrace = 30 * time.Second
)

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

// crashLog is f's crash log, beside its watch log, which its worker's
// stdout and stderr are appended to: a crash's trace.
func crashLog(d paths.Dirs, f spec.Fleet) (string, error) { return projectFile(d, f.Name, crashFile) }

// EngineRun is skein engine run, as the Engine's unit runs it: a worker
// for each fleet handed to the Engine, until ctx ends, as a stop's SIGTERM
// or ^C ends the command's, when every worker is ended and it exits 0, so
// the service manager leaves it stopped. What it says goes to the unit's
// log, a line at a time.
func EngineRun(ctx context.Context, d paths.Dirs) int {
	list, err := fleets(d)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("the Engine can't run: %v", err))
	}
	_, log := con.Passthrough() // the unit's log
	say := func(format string, a ...any) {
		_, _ = fmt.Fprintf(log, "%s %s\n", time.Now().UTC().Format(time.RFC3339), fmt.Sprintf(format, a...)) //nolint:errcheck // the unit's log; a write there that fails has no one left to tell
	}
	say("the Engine runs a worker for each fleet in its list, read every %s", engineEvery)
	err = Engine.Run(ctx, spec.Workers{
		Program: skeinPath(),
		Args:    func(f spec.Fleet) []string { return engineArgs(d, f) },
		Env:     func(f spec.Fleet) []string { return engine.WorkerEnv(os.Environ(), f, engineFleetVar) }, //nolint:forbidigo // the worker takes the environment the Engine's unit gave it, as the watch took its unit's
		Log:     func(f spec.Fleet) (string, error) { return crashLog(d, f) },
		Fleets:  list.Read,
		Every:   engineEvery, Again: engineAgain, Grace: engineGrace,
		Say: say,
	})
	if err != nil {
		say("the Engine stops: %v", err)
		return ending.As(ending.Failed, 1)
	}
	say("the Engine stops; every worker is ended")
	return 0
}

// engineArgs is skein's line for f's worker, logging to its day log.
func engineArgs(d paths.Dirs, f spec.Fleet) []string {
	log, _ := projectFile(d, f.Name, "watch.log") //nolint:errcheck // no log file is the watch's default
	return engine.WorkerArgs(f, log)
}

// engineUnit is the Engine's unit file and unit: this binary's engine run,
// with skein's folders and its own folder on PATH. A fleet's settings, its
// PATH and config home among them, are its worker's (launchdEnv, handed
// over with the fleet), so one fleet's up never moves another's watch.
func engineUnit(d paths.Dirs) (string, spec.ServiceUnit, error) {
	env := engine.Env(d.Home, os.Environ(), "TMPDIR") //nolint:forbidigo // skein's folders as this shell has them, and TMPDIR, where the socket is with no run folder
	env["PATH"] = launchd().UnitPath(skeinPath(), "")
	if systemdHere {
		env[watchUnitVar] = launchd().EngineLabel()
	}
	return engine.Unit(launchd(), d.State, skeinPath(), env)
}

// configHomeLine says which runtime config home a watch with env runs
// with. The Engine outlives the shell that handed the fleet over, so a
// shell on another config home is said where the fleet is handed, never
// passed on unseen (#206).
func configHomeLine(env map[string]string) string {
	if v := env[spec.ConfigDirVar]; v != "" {
		return "the watch runs with " + spec.ConfigDirVar + "=" + v
	}
	return "the watch runs with the default config home"
}

// ensureEngine installs the Engine's unit where the host holds none or it
// changed, and runs it again when project's watch is stale, as after an
// upgrade. 0 when the Engine is installed and runs.
func ensureEngine(ctx context.Context, d paths.Dirs, project string) int {
	path, unit, err := engineUnit(d)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not tell where the Engine's unit goes: %v", err))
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
		con.Change("write %s  runs the Engine at login, and again if it dies", ui.Name(path))
		if job.Installed {
			con.Change("unload %s  its %s changed", label, unitWord())
		}
	}
	switch why := stale(d, project, job); {
	case !job.Installed || changed:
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
		con.Info("%s", con.Note(fmt.Sprintf("%s is loaded and runs, unchanged: it starts %s's worker within %s", label, project, engineEvery)))
	}
	return 0
}

// handOver lists f with the Engine, said with the config home its watch
// runs with, where it is not listed so already. 0 when it is listed.
func handOver(ctx context.Context, list spec.FleetList, f spec.Fleet) int {
	listed, err := engine.Listed(list, f)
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

// dropOldUnit removes project's own watch unit from before the Engine,
// where the host holds it or its file is there, so one project never has
// two watches. 0 when none is left.
func dropOldUnit(ctx context.Context, project string) int {
	label := oldLabel(project)
	found, err := engine.Find(ctx, launchd(), nil, project)
	if err == nil {
		err = found.OldErr
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read whether %s is loaded: %v%s", label, err, noSession()))
	}
	if !found.Old.Installed && !found.OldThere {
		return 0
	}
	con.Change("remove %s  %s's own unit from before the Engine, which runs its watch now", label, project)
	if con.DryRun() {
		return 0
	}
	if err := launchd().Remove(ctx, label); err != nil {
		return ui.Die("could not remove %s: %v", label, err)
	}
	return 0
}
