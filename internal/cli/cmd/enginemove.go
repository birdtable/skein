package cmd

// The Engine's login item over an update that puts the programs in an app,
// and over the way back from one. The item from before names the plain
// program, where the release now has a link into the app: it runs the new
// Engine, but the system shows it by the link's name. What stops the Engine
// anyway moves the item, so no Engine ends for it alone.

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/programs"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// oldView is the name the view's own login item had, from before the Engine
// served it: it runs a command skein no longer has.
const oldView = "view"

// movedItem is the Engine's login item with its program where this release has
// it, or with back where every release has it, the path it is typed by: an
// older release puts its plain program there. ok is whether the item that
// starts at login is to be moved: one that runs this release's Engine by
// another path. One that runs the Engine of a skein elsewhere is not this
// skein's to move, and one that can't be read is left as it is.
func movedItem(ctx context.Context, d paths.Dirs, back bool) (unit spec.ServiceUnit, job spec.ServiceJob, ok bool) {
	l := loginService()
	if l == nil {
		return unit, job, false
	}
	job, err := l.State(ctx, l.EngineLabel())
	if err != nil || !job.Enabled {
		return unit, job, false
	}
	path, unit, err := engineUnit(d)
	if err != nil || job.Path != "" && job.Path != path {
		return unit, job, false
	}
	runs, err := l.UnitProgram(path)
	if err != nil {
		return unit, job, false
	}
	if back {
		unit.Skein = programs.Typed(unit.Skein, programs.Engine())
	}
	return unit, job, runs != unit.Skein && programs.SameRelease(runs, unit.Skein, programs.Engine())
}

// sayItem says that the login item is moved, before anything acts and in a
// dry run.
func sayItem(ctx context.Context, d paths.Dirs, back bool) {
	if unit, _, ok := movedItem(ctx, d, back); ok {
		con.Change("move %s  the login item runs %s", unit.Label, ui.Name(unit.Skein))
	}
}

// moveItem moves the login item once no Engine runs, which leaves it stopped,
// and is whether it did. A failure is said with what mends it, and fails
// nothing.
//
// On the way back an item whose Engine failed is taken down and written for
// the next login: the host starts such a one again, and a move would do so at
// once, and bring this release's Engine up over databases set back for the
// older one.
func moveItem(ctx context.Context, d paths.Dirs, back bool) bool {
	unit, job, ok := movedItem(ctx, d, back)
	if !ok {
		return false
	}
	l, moved := loginService(), false
	var err error
	if back && job.Installed && job.Phase != spec.PhaseStopped {
		if err = l.Remove(ctx, unit.Label); err == nil {
			err = l.Enable(ctx, unit)
		}
	} else {
		moved, err = l.Move(ctx, unit)
	}
	if err != nil {
		mends := names.Tool + " " + names.EngineRestart + " tries again"
		if back {
			mends = "once the other release's programs are in place, " + names.Expand(names.Tool+" {init}") + " writes it"
		}
		con.Info("%s", con.Attn("the login item was not moved: "+err.Error()+"; "+mends))
	}
	return moved
}

// startMoved moves the login item and is how a restart starts the Engine's
// unit then: a moved one is down, and a Restart would end what it has just
// started.
func startMoved(ctx context.Context, d paths.Dirs) func(spec.Service, context.Context, string) error {
	if moveItem(ctx, d, false) {
		return spec.Service.Start
	}
	return spec.Service.Restart
}
