package cmd

// up --apply --watch and down where no login service runs the Engine, as
// on Windows and FreeBSD: the fleet is handed to the Engine's list and
// taken back, and the Engine runs where a person starts it, skein-engine,
// beside skein, in a terminal. Nothing starts it unasked (R1).

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// engineLine runs the Engine in a terminal: skein-engine beside this skein.
func engineLine() string { return EngineBeside(skeinPath()) }

// handNote is what up --watch's dry run says --apply would do with the
// fleet: hand it to the Engine, and write its unit where a login service
// runs it, or name the line that runs it where none does.
func handNote(d paths.Dirs) string {
	if !launchdHere {
		return "--apply hands the fleet to the Engine, which no login service runs here: " + engineLine() + " in a terminal runs it; " + configHomeLine(launchdEnv(d))
	}
	return "--apply hands the fleet to the Engine and writes its " + watchUnitName() + ": " + configHomeLine(launchdEnv(d))
}

// handHere hands fl to the Engine's list where no login service runs the
// Engine, and says what runs it. 0 when it is listed.
func handHere(ctx context.Context, fl *crew) int {
	project := fl.Roster.Project
	list, err := fleets(fl.Dirs)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not hand %s to the Engine: %v", project, err))
	}
	if code := handOver(ctx, list, spec.Fleet{Name: project, File: rosterPath(fl.Roster), Env: launchdEnv(fl.Dirs)}, func() error { _, _, down := wakeEngine(ctx, fl.Dirs, project, "nothing is handed to it"); return down }); code != 0 {
		return code
	}
	return ui.End(ui.Done(fmt.Sprintf("%s is handed to the Engine, and no login service runs the Engine on this system: %s in a terminal runs every fleet handed to it; %s takes %s back",
		project, engineLine(), names.Expand(names.Tool+" {down} --apply"), project)))
}

// downHere takes project off the Engine's list where no login service runs
// the Engine: the Engine ends its worker at its next read of the list.
func downHere(d paths.Dirs, project string) int {
	ctx := context.Background() //nolint:forbidigo // down is handed no context, as Down's own read below it is not
	list, err := fleets(d)
	var have []spec.Fleet
	if err == nil {
		have, err = list.Read(ctx)
	}
	if errors.Is(err, spec.ErrEngineDown) && !unitInstalled(ctx) {
		return ui.End(ui.Done(project + " is not handed to the Engine: there is no " + unitWord() + " to run it"))
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("%s", engine.DownRefusal(err)))
	}
	if !slices.ContainsFunc(have, func(f spec.Fleet) bool { return f.Name == project }) {
		return ui.End(ui.Done(project + " is not handed to the Engine"))
	}
	con.Change("take %s off the Engine  its worker ends at the Engine's next read; the agents run on", project)
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing taken off", applyLine(names.Expand(names.Tool+" {down} --apply"))))
	}
	if _, err := list.Take(ctx, project); err != nil {
		return ui.Die("could not take %s off the Engine: %v", project, err)
	}
	return ui.End(ui.Done(project + " is off the Engine"))
}
