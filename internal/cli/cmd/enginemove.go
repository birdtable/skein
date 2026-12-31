package cmd

// The Engine's login item over an update that puts the programs in an app,
// and over the way back from one. The item from before names the plain
// program, where the release now has a link into the app: it runs the new
// Engine, but the system shows it by the link's name. What stops the Engine
// anyway writes the item again, so no Engine ends for it alone.

import (
	"context"
	"path/filepath"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/programs"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// oldView is the name the view's own login item had, from before the Engine
// served it: it runs a command skein no longer has.
const oldView = "view"

// engineItem is the Engine's login item: the program it runs, and its unit as
// this skein writes it. It is ok where one is installed and starts at login,
// and both could be read: any other is left as it is.
func engineItem(ctx context.Context, d paths.Dirs) (runs string, unit spec.ServiceUnit, ok bool) {
	l := loginService()
	if l == nil {
		return "", unit, false
	}
	job, err := l.State(ctx, l.EngineLabel())
	if err != nil || !job.Installed || !job.Enabled || heldOff(d) {
		return "", unit, false
	}
	if _, unit, err = engineUnit(d); err != nil {
		return "", unit, false
	}
	runs, err = l.UnitProgram(job.Path)
	return runs, unit, err == nil
}

// movedItem is the login item to write as the Engine starts, and whether
// there is one: the installed one runs this very Engine by another name, or
// the one an earlier release left in the same folder under it. One that runs
// the Engine of a skein elsewhere is not this skein's to move.
func movedItem(ctx context.Context, d paths.Dirs) (spec.ServiceUnit, bool) {
	runs, unit, ok := engineItem(ctx, d)
	if !ok || filepath.Base(runs) == filepath.Base(unit.Skein) {
		return unit, false
	}
	return unit, resolved(runs) == resolved(unit.Skein) || resolved(programs.Folder(runs)) == resolved(programs.Folder(unit.Skein))
}

// tidyItems says that the start to come writes the Engine's login item again
// (movedItem), and takes away the view's from before the Engine.
func tidyItems(ctx context.Context, d paths.Dirs) {
	if unit, moves := movedItem(ctx, d); moves {
		con.Change("write %s  the login item runs %s", unit.Label, ui.Name(unit.Skein))
	}
	dropOldUnit(ctx, oldView)
}

// startsItem is start, or where the login item moves its install, which
// runs it.
func startsItem(ctx context.Context, d paths.Dirs, start func(spec.Service, context.Context, string) error) func(spec.Service, context.Context, string) error {
	unit, moves := movedItem(ctx, d)
	if !moves {
		return start
	}
	return func(l spec.Service, ctx context.Context, _ string) error { return l.Install(ctx, unit) }
}

// itemBack is the login item for a release a person goes back to, which puts
// its Engine where this one has a link, and whether there is one to write: an
// item with the app's name would go on starting this release's.
func itemBack(ctx context.Context, d paths.Dirs) (spec.ServiceUnit, bool) {
	runs, unit, ok := engineItem(ctx, d)
	plain := programs.Typed(unit.Skein, programs.Engine)
	back := ok && plain != unit.Skein && runs != plain && resolved(runs) == resolved(unit.Skein)
	unit.Skein = plain
	return unit, back
}

// writeItemBack writes itemBack's for the next login, once no Engine runs. A
// failure is said with what mends it, and fails nothing: the databases are
// set back by then.
func writeItemBack(ctx context.Context, d paths.Dirs) {
	unit, back := itemBack(ctx, d)
	if !back {
		return
	}
	l := loginService()
	err := l.Remove(ctx, unit.Label) // the host holds the one that runs the app's
	if err == nil {
		err = l.Enable(ctx, unit)
	}
	if err != nil {
		con.Info("%s", con.Attn("the login item was not written: "+err.Error()+"; once the other release's programs are in place, "+names.Expand(names.Tool+" {init}")+" writes it"))
	}
}
