package cmd

// The Engine's login item over an update that puts the programs in an app,
// and over the way back from one. The item from before names the plain
// program, where the release now has a link into the app: it runs the new
// Engine, but the system shows it by the link's name. What stops the Engine
// anyway writes the item again, so no Engine ends for it alone.

import (
	"cmp"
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

// An engineItem is the Engine's login item: the program it runs, its unit as
// this skein writes it, and whether the host has loaded it: one turned on
// since the last login is a file alone until the next.
type engineItem struct {
	runs   string
	unit   spec.ServiceUnit
	loaded bool
}

// readItem is the Engine's login item, ok where one starts at login and both
// its programs could be read: any other is left as it is.
func readItem(ctx context.Context, d paths.Dirs) (i engineItem, ok bool) {
	l := loginService()
	if l == nil {
		return i, false
	}
	job, err := l.State(ctx, l.EngineLabel())
	if err != nil || !job.Enabled || heldOff(d) {
		return i, false
	}
	path, unit, err := engineUnit(d)
	if err != nil {
		return i, false
	}
	runs, err := l.UnitProgram(cmp.Or(job.Path, path))
	return engineItem{runs, unit, job.Installed}, err == nil
}

// movedItem is the login item to write as the Engine starts, and whether
// there is one: the installed one runs this very Engine by another name, or
// the one an earlier release left in the same folder under it. One that runs
// the Engine of a skein elsewhere is not this skein's to move.
func movedItem(ctx context.Context, d paths.Dirs) (engineItem, bool) {
	i, ok := readItem(ctx, d)
	own := i.unit.Skein
	if !ok || filepath.Base(i.runs) == filepath.Base(own) {
		return i, false
	}
	return i, resolved(i.runs) == resolved(own) || resolved(programs.Folder(i.runs)) == resolved(programs.Folder(own))
}

// tidyItems says that the start to come writes the Engine's login item again
// (movedItem), and takes away the view's from before the Engine. An item the
// host has not loaded is written here: no start goes through it.
func tidyItems(ctx context.Context, d paths.Dirs) {
	if i, moves := movedItem(ctx, d); moves {
		con.Change("write %s  the login item runs %s", i.unit.Label, ui.Name(i.unit.Skein))
		if !i.loaded && !con.DryRun() {
			sayUnwritten(loginService().Enable(ctx, i.unit), "")
		}
	}
	dropOldUnit(ctx, oldView)
}

// startsItem is start, or where the login item moves its install, which
// runs it.
func startsItem(ctx context.Context, d paths.Dirs, start func(spec.Service, context.Context, string) error) func(spec.Service, context.Context, string) error {
	i, moves := movedItem(ctx, d)
	if !moves || !i.loaded {
		return start
	}
	return func(l spec.Service, ctx context.Context, _ string) error { return l.Install(ctx, i.unit) }
}

// itemBack is the login item for a release a person goes back to, which puts
// its Engine where this one has a link, and whether there is one to write: an
// item with the app's name would go on starting this release's.
func itemBack(ctx context.Context, d paths.Dirs) (engineItem, bool) {
	i, ok := readItem(ctx, d)
	own, plain := i.unit.Skein, programs.Typed(i.unit.Skein, programs.Engine)
	i.unit.Skein = plain
	return i, ok && plain != own && i.runs != plain && resolved(i.runs) == resolved(own)
}

// writeItemBack writes itemBack's for the next login, once no Engine runs. A
// failure is said with what mends it, and fails nothing: the databases are
// set back by then.
func writeItemBack(ctx context.Context, d paths.Dirs) {
	i, back := itemBack(ctx, d)
	if !back {
		return
	}
	l := loginService()
	var err error
	if i.loaded { // the host holds the one that runs the app's
		err = l.Remove(ctx, i.unit.Label)
	}
	if err == nil {
		err = l.Enable(ctx, i.unit)
	}
	sayUnwritten(err, "once the other release's programs are in place, ")
}

// sayUnwritten says that the login item was not written, and what mends it
// when.
func sayUnwritten(err error, when string) {
	if err != nil {
		con.Info("%s", con.Attn("the login item was not written: "+err.Error()+"; "+when+names.Expand(names.Tool+" {init}")+" writes it"))
	}
}
