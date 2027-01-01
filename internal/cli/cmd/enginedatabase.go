package cmd

// skein-database beside the Engine: a person's engine stop or restart ends it
// once the Engine has ended, and doctor says of both programs which is missing, which
// is of another release, and which runs outside its lock.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/buildname"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/programs"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// DatabaseProgram is what a command asks of the one skein-database of a state
// folder, which cmd/skein wires.
type DatabaseProgram struct {
	// Held is whether one holds the lock, and its process, 0 where the lock's
	// note names none yet.
	Held func(state string) (pid int, held bool, err error)
	// Stop ends the one that holds it, and is its process, 0 where none ran.
	Stop func(ctx context.Context, state string) (int, error)
	// Health is what one that runs says of itself.
	Health func(ctx context.Context, state string) (spec.DatabaseHealth, error)
	// Start starts program, a skein-database, on state where none runs, and
	// returns once it answers.
	Start func(ctx context.Context, state, program string) error
	// OnDisk names the databases the state folder holds.
	OnDisk func(d paths.Dirs) ([]string, error)
	// Step has program, a skein-database, bring each of names in state to its
	// own layout, or with back set to that older release's, and ends it:
	// databaseclient's Step.
	Step func(ctx context.Context, state, program string, names []string, back string) ([]spec.BrokenDatabase, error)
}

// Database is the binary's DatabaseProgram; unwired, nothing is said of
// skein-database and nothing ends it.
var Database DatabaseProgram //nolint:gochecknoglobals // wired by cmd/skein

// sayDatabaseStop is what a stop or a restart says it does to skein-database, before it
// acts and in a dry run.
func sayDatabaseStop(state string) {
	if Database.Held == nil {
		return
	}
	switch pid, held, err := Database.Held(state); {
	case err != nil:
		con.Info("%s", con.Note(fmt.Sprintf("whether %s runs is not read: %v", spec.DatabaseProgram, err)))
	case held && pid == 0: // it starts: its lock's note names no process yet
		con.Change("stop %s", spec.DatabaseProgram)
	case held:
		con.Change("stop %s, process %d", spec.DatabaseProgram, pid)
	}
}

// engineAlreadyDown is a stop that finds no Engine: skein-database can run
// without one, and is ended all the same.
func engineAlreadyDown(ctx context.Context, d paths.Dirs, o EngineStopOptions) int {
	sayDatabaseStop(d.State)
	if o.BackTo != "" {
		sayDatabasesBack(ctx, d, o.BackTo)
		if con.DryRun() {
			return ui.End(ui.Done("the Engine is not running; a dry run: nothing was set back"))
		}
		return databasesBack(ctx, d, o.BackTo, noneParked(o.Park))
	}
	said := "the Engine is not running" + noneParked(o.Park)
	if con.DryRun() {
		return ui.End(ui.Done(said))
	}
	return endsWithDatabase(ctx, d.State, said)
}

// endsWithDatabase ends skein-database, after the Engine, which writes
// through it until its own end, and then the command, on said.
func endsWithDatabase(ctx context.Context, state, said string) int {
	if Database.Stop == nil {
		return ui.End(ui.Done(said))
	}
	pid, err := Database.Stop(ctx, state)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("%s, but %s was not stopped: %v; %s %s tries again", said, spec.DatabaseProgram, err, names.Tool, names.EngineStop))
	}
	if pid != 0 {
		said += "; " + spec.DatabaseProgram + " is stopped too"
	}
	return ui.End(ui.Done(said))
}

// databaseEnded ends skein-database between a restart's two Engines, so that
// the one the new Engine starts reads machine.toml again and holds no write
// that hangs. It is the end of a command whose Engine must not start, 0 where
// it may: one that is not ended is named, and nothing starts beside it.
func databaseEnded(ctx context.Context, state string) int {
	if Database.Stop == nil {
		return 0
	}
	if _, err := Database.Stop(ctx, state); err != nil {
		return ending.As(ending.Failed, ui.Die("the Engine is stopped and was not started again, as %s was not stopped: %v; %s %s tries again",
			spec.DatabaseProgram, err, names.Tool, names.EngineRestart))
	}
	return 0
}

// betweenEngines is what a restart does once the old Engine has ended and
// before the new one starts: skein-database ended, then the databases
// stepped. 0 is that the new one may start.
func betweenEngines(ctx context.Context, d paths.Dirs) int {
	if code := databaseEnded(ctx, d.State); code != 0 {
		return code
	}
	return stepDatabases(ctx, d)
}

// restartWithNone is a restart that finds no Engine: skein-database can run
// without one, and is ended before the Engine starts all the same.
func restartWithNone(ctx context.Context, d paths.Dirs, who string) int {
	sayDatabaseStop(d.State)
	if !con.DryRun() {
		if code := databaseEnded(ctx, d.State); code != 0 {
			return code
		}
	}
	return engineStart(ctx, d, who)
}

// programWarnings is doctor's lines for the programs beside skein.
func programWarnings(ctx context.Context, d paths.Dirs) []string {
	return slices.Concat(missingPrograms(), oldPrograms(ctx, d.State), brokenDatabases(ctx, d.State), foreignPrograms(ctx, d))
}

// brokenDatabases is a line for each database that the skein-database that
// runs can't open, with why. One that can't be asked is oldPrograms's to say.
func brokenDatabases(ctx context.Context, state string) []string {
	if state == "" || Database.Held == nil || Database.Health == nil {
		return nil
	}
	if _, held, err := Database.Held(state); err != nil || !held {
		return nil
	}
	h, err := Database.Health(ctx, state)
	if err != nil {
		return nil
	}
	var out []string
	for _, b := range h.Broken {
		out = append(out, fmt.Sprintf("the database %s is not open: %s. Its next request tries again, and %s %s puts a backup in its place",
			b.Name, b.Reason, names.Tool, names.Restore))
	}
	return out
}

// programMissing is what is said of a program that is not beside skein.
const programMissing = "%s is missing: a release carries it beside skein, and go install gives skein alone"

// missingPrograms is a line for each program skein can't do without that is
// not beside it, where a release puts it and a start looks for it. The small
// hook program is not one: without it the hooks run skein, as an .rpm's do.
func missingPrograms() []string {
	if Runnable == nil {
		return nil
	}
	own := EngineBeside(skeinPath())
	var out []string
	for _, p := range []string{own, engine.DatabaseBeside(own)} {
		if !Runnable(p) {
			out = append(out, fmt.Sprintf(programMissing, p))
		}
	}
	return out
}

// oldPrograms is a line for each program that runs and is of another build
// than this skein's, and for a skein-database that can't be asked.
func oldPrograms(ctx context.Context, state string) []string {
	if state == "" || thisBuild == (buildname.Build{}) {
		return nil
	}
	var out []string
	other := func(p programs.Part, runs, mend string) {
		if want := p.Name + " " + thisBuild.String(); runs != "" && runs != want {
			out = append(out, fmt.Sprintf("%s runs, and this skein is %s: %s", strings.Replace(runs, p.Name+" ", p.Title+" ", 1), thisBuild, mend))
		}
	}
	if EngineDoor != nil && EngineDoor(state).Up(ctx) == nil {
		other(programs.Engine(), lastBuild(state), names.Tool+" "+names.EngineRestart+" starts this release's")
	}
	if Database.Held == nil || Database.Health == nil {
		return out
	}
	pid, held, err := Database.Held(state)
	if err == nil && held {
		var h spec.DatabaseHealth
		h, err = Database.Health(ctx, state)
		other(programs.Database(), h.Build, names.Tool+" "+names.EngineStop+" ends it")
	}
	switch {
	case err != nil && held:
		out = append(out, fmt.Sprintf("%s, process %d, holds its lock and its build is not read: %v", spec.DatabaseTitle, pid, err))
	case err != nil:
		out = append(out, fmt.Sprintf("whether %s runs is not read: %v", spec.DatabaseTitle, err))
	}
	return out
}
