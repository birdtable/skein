package cmd

// The way back to an older release. It refuses a database this one stepped,
// and has no command for that, so this release's skein engine stop --back-to
// sets each database back to the older one's layout, every table and row kept,
// before the older programs take this one's place.

import (
	"context"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// canGoBack refuses, before anything stops, a release whose layout is not
// known and a machine where nothing can set the databases back. 0 where the
// way back is open, or release is "" and none is asked for.
func canGoBack(release string) int {
	if release == "" {
		return 0
	}
	if _, err := spec.DatabaseLayoutOf(release); err != nil {
		return ending.As(ending.Usage, ui.Die("nothing was stopped: %v", err))
	}
	if Database.OnDisk == nil || Database.Step == nil {
		return ending.As(ending.Failed, ui.Die("nothing was stopped: this skein can't ask %s", spec.DatabaseProgram))
	}
	if program := engine.DatabaseBeside(EngineBeside(skeinPath())); Runnable != nil && !Runnable(program) {
		return ending.As(ending.Failed, ui.Die("nothing was stopped: %s sets the databases back, and it is missing: a release carries it beside skein", program))
	}
	return 0
}

// sayDatabases is what a restart, or a stop on the way back to release, says
// of the databases before it acts; a plain stop leaves them as they are.
func sayDatabases(ctx context.Context, d paths.Dirs, again bool, release string) {
	switch {
	case again:
		sayDatabaseSteps(d)
	case release != "":
		sayDatabasesBack(ctx, d, release)
	}
}

// sayDatabasesBack is what a stop on the way back to release says of the
// login item and the databases before it acts, and in a dry run.
func sayDatabasesBack(ctx context.Context, d paths.Dirs, release string) {
	if i, back := itemBack(ctx, d); back {
		con.Change("write %s  the login item runs %s", i.unit.Label, ui.Name(i.unit.Skein))
	}
	todo, err := Database.OnDisk(d)
	if err != nil {
		con.Info("%s", con.Note(err.Error()))
		return
	}
	con.Change("set %s back to %s's layout, every row kept", plural(len(todo), "database", "databases"), release)
}

// databasesBack sets the databases back to release's layout once no Engine
// runs, which ends skein-database too, and ends the stop on what to do next and
// on stay. One that does not open is named, and is as release would find it.
func databasesBack(ctx context.Context, d paths.Dirs, release, stay string) int {
	again := names.Tool + " " + names.EngineStop + " --back-to " + release + " tries again"
	todo, err := Database.OnDisk(d)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("the Engine is stopped, and no database was set back: %v; %s", err, again))
	}
	broken, err := Database.Step(ctx, d.State, engine.DatabaseBeside(EngineBeside(skeinPath())), todo, release)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("the Engine is stopped, and not every database was set back to %s: %s; %s", release, strings.TrimSpace(err.Error()), again))
	}
	if len(broken) > 0 {
		var why []string
		for _, b := range broken {
			why = append(why, b.Name+": "+b.Reason)
		}
		return ending.As(ending.Failed, ui.Die("the Engine is stopped, and every database that opens is set back to %s; not set back, as it does not open: %s; %s", release, strings.Join(why, "; "), again))
	}
	writeItemBack(ctx, d)
	return ui.End(ui.Done(fmt.Sprintf("the Engine is stopped and the databases are at %s's layout: put %s's programs in place of this release's, then run %s %s%s",
		release, release, names.Tool, names.EngineStart, stay)))
}
