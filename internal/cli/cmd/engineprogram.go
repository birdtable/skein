package cmd

// The Engine's program: skein-engine, in the folder of the running skein
// and never looked up on PATH, which the Engine's login unit runs. Where it
// is not there, as after go install, which gives skein alone, setup says
// so and up --apply --watch refuses before it changes anything.

import (
	"context"
	"errors"
	"os"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// Runnable is whether a program is there to run, which cmd/skein wires;
// unwired, whether the Engine's program is there is unread.
var Runnable func(path string) bool //nolint:gochecknoglobals // wired by cmd/skein

// EngineBeside is where the Engine's program is for a skein at the given
// path: engine.Beside, and a test's stand-in in its place.
var EngineBeside = engine.Beside //nolint:gochecknoglobals // test seam: a test of the command tree puts its own in its place

// engineProgram is the Engine's program beside this skein, and the error
// that says it is not there.
func engineProgram() (string, error) { return engine.ProgramAt(EngineBeside(skeinPath()), Runnable) }

// watchReady is 0 where up --apply --watch may go on: under a login
// service this binary is the one the Engine runs (watchBinary), and the
// Engine's program is beside it. Its refusal comes before anything changes.
func watchReady(d paths.Dirs, this bool) int {
	if launchdHere {
		if code := watchBinary(d, this); code != 0 {
			return code
		}
	}
	if _, err := engineProgram(); err != nil {
		return ending.As(ending.NotReady, ui.Die("%v", err))
	}
	return 0
}

// sayHand is up --watch's dry run's note of what --apply does with the
// fleet, and its refusal where the Engine's program is not there.
func sayHand(d paths.Dirs) {
	con.Info("%s", con.Note(handNote(d)))
	if _, err := engineProgram(); err != nil {
		con.Info("%s", con.Attn("--apply would refuse: "+err.Error()))
	}
}

// installedEngine is the Engine's program beside the installed skein, that
// skein, and what named it, for doctor.
func installedEngine(d paths.Dirs) (path, skein, from string) {
	p, from := installedSkein(d)
	return resolved(EngineBeside(p)), resolved(p), from
}

// moveUnits is setup's moves of the login units: each project's own from
// before the Engine (moveOldUnits), then the Engine's own (moveEngine). The
// count of those that failed.
func moveUnits(ctx context.Context, d paths.Dirs, project, roster string) int {
	failed := 0
	if moveOldUnits(ctx, d, project, roster) {
		failed++
	}
	if moveEngine(ctx, d, project) {
		failed++
	}
	return failed
}

// unitFailed is the end of a command that could not tell the Engine's
// unit: not ready where its program is not there, else failed.
func unitFailed(err error) int {
	if errors.Is(err, engine.ErrNoProgram) {
		return ending.As(ending.NotReady, ui.Die("%v", err))
	}
	return ending.As(ending.Failed, ui.Die("could not tell where the Engine's unit goes: %v", err))
}

// engineUnit is the Engine's unit file and unit: its program beside this
// binary, skein's folders, its own folder and this shell's git's on PATH,
// and machine.toml's [engine] for the start again. A fleet's settings, its PATH and config
// home among them, are its worker's (launchdEnv, handed over with the
// fleet), so one fleet's up never moves another's watch.
func engineUnit(d paths.Dirs) (string, spec.ServiceUnit, error) {
	program, missing := engineProgram()
	mc, unread := thisMachineConfig(d)
	if err := errors.Join(missing, unread); err != nil {
		return "", spec.ServiceUnit{}, err
	}
	env := engine.Env(d.Home, os.Environ()) //nolint:forbidigo // where skein's folders are, as this shell has them, which the Engine's unit carries
	if systemdHere {
		env[watchUnitVar] = launchd().EngineLabel()
	}
	return engine.Unit(launchd(), d.State, engine.Programs{Skein: skeinPath(), Engine: program, GitFolder: engine.GitFolder(os.Getenv("PATH"), Runnable)}, env, mc.Engine.ServiceRestart()) //nolint:forbidigo // cli.config.3: where this shell's git is, which nothing hands the surface
}

// moveEngine is setup's: where a login service runs, it says the step to
// start the Engine at boot, a person's (R6). An installed Engine unit that
// runs anything but the Engine's program beside this skein, as engine run
// did, is written again and loaded again; where that program is not there it
// is said by name, and the unit is left as it is. True when a step failed.
func moveEngine(ctx context.Context, d paths.Dirs, project string) bool {
	path, unit, err := engineUnit(d)
	if errors.Is(err, engine.ErrNoProgram) {
		con.Info("%s", con.Attn(err.Error()))
	}
	if !launchdHere {
		return false
	}
	con.Info("%s", con.Note(loginItemLine())) // starting at boot is off, and turning it on is a person's step (R6)
	move, err := engine.Moving(ctx, launchd(), path, unit, err)
	switch {
	case err != nil:
		con.Info("%s", con.Attn(err.Error()))
		return true
	case move && con.DryRun():
		con.Change("write %s  runs %s, the Engine's program beside skein, %s", ui.Name(path), unit.Skein, engine.When(unit))
	case move:
		return ensureEngine(ctx, d, project) != 0
	}
	return false
}
