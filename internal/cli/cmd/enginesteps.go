package cmd

// The databases' layout, before the first Engine of another release starts:
// that release's skein-database steps each one on disk while no Engine has it
// open, so a step that fails is said to the person who typed the line and the
// Engine before can still open them.

import (
	"context"
	"errors"
	"strings"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// databasesToStep names the databases a start of the Engine has
// skein-database step first: those on disk, where the last Engine was of
// another build than this skein or its build is not read, and none where it
// was of this one, so a plain restart stays inside a tool call's wait.
func databasesToStep(d paths.Dirs) ([]string, error) {
	if Database.OnDisk == nil || Database.Step == nil || lastBuild(d.State) == engine.Program+" "+thisBuild.String() {
		return nil, nil
	}
	return Database.OnDisk(d)
}

// sayDatabaseSteps is what a start says of the databases before it acts, and
// in a dry run.
func sayDatabaseSteps(d paths.Dirs) {
	switch todo, err := databasesToStep(d); {
	case err != nil:
		con.Info("%s", con.Note(err.Error()))
	case len(todo) > 0:
		con.Change("bring %s to this release's layout, a copy of each kept first where it has a step to take", plural(len(todo), "database", "databases"))
	}
}

// stepDatabases steps the databases before the Engine starts, and is the end
// of a command whose Engine must not start, 0 where it may: one database that
// does not open for another reason is said and left to the Engine, which
// serves the rest.
func stepDatabases(ctx context.Context, d paths.Dirs) int {
	todo, err := databasesToStep(d)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("the Engine was not started: %v", err))
	}
	if len(todo) == 0 {
		return 0
	}
	program := engine.DatabaseBeside(EngineBeside(skeinPath()))
	if Runnable != nil && !Runnable(program) {
		con.Info("%s", con.Note(program+" is missing, so the Engine steps the databases itself: a release carries it beside skein"))
		return 0
	}
	broken, err := Database.Step(ctx, d.State, program, todo, "")
	for _, b := range broken {
		con.Info("%s", con.Note(b.Name+" does not open: "+b.Reason))
	}
	switch {
	case errors.Is(err, spec.ErrNotStepped):
		return ending.As(ending.Failed, ui.Die("the Engine was not started, as a database was not brought to this release's layout: %v; %s %s tries again", err, names.Tool, names.EngineStart))
	case err != nil:
		return ending.As(ending.Failed, ui.Die("the Engine was not started: the databases could not be brought to this release's layout: %s; %s %s tries again",
			strings.TrimSpace(err.Error()), names.Tool, names.EngineStart))
	}
	return 0
}
