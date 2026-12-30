package cmd

// What the machine needs before a fleet can run on it: skein's plugin, the
// fleet in the machine's registry and the policy floor. fleet init takes
// these steps when it is run, and fleet start takes any still missing, since
// a clone on a second machine never runs init. The app's new fleet runs
// fleet init, so all three are this code.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// rosterPolicy is plan.RosterFloor, which the README's picture swaps to
// name the managed file where a Linux has it on every system.
var rosterPolicy = plan.RosterFloor //nolint:gochecknoglobals // a test's seam

// readyMachine takes each step the machine still needs for t's fleet, a line
// each, and only says them in a dry run. It returns what is left for a person.
func readyMachine(d paths.Dirs, t *roster.Tree) ([]string, error) {
	if err := ensurePlugin(d); err != nil {
		return nil, fmt.Errorf("could not write skein's plugin: %w", err)
	}
	floor := func() []string { return floorSteps(rosterPolicy(t, writesFloor(d))) } // it prints, so after the register line
	if at := noEngineAt(d); at != "" {
		return append([]string{fmt.Sprintf("put a release's %s at %s: %s is not there, so %s is not registered yet, and %s does it then",
			engine.Program, ui.Name(at), engine.Program, t.Formation.Project, names.Expand(names.Tool+" {up}"))}, floor()...), nil
	}
	if err := registerFor(d, t.Formation); err != nil {
		return nil, fmt.Errorf("could not register %s: %w", t.Formation.Project, err)
	}
	return floor(), nil
}

// noEngineAt is where the Engine's program belongs on a machine that has
// none, as after go install, and "" where it is there or an Engine answers.
// The Engine keeps the registry, so with none no fleet is registered and no
// name can be looked up: fleet start does both once there is one.
func noEngineAt(d paths.Dirs) string {
	at, err := engineProgram()
	if !errors.Is(err, engine.ErrNoProgram) {
		return ""
	}
	if _, err := registry.Read(d); !errors.Is(err, spec.ErrEngineDown) {
		return ""
	}
	return at
}

// readyForStart is readyMachine for a person's fleet start, which also takes
// away the fleet's own watch unit from before the Engine: once the fleet is
// registered, since the unit is found by the fleet's name and a name another
// fleet has is refused there. What a person has left to do stops no start, so
// it is said and the start goes on.
func readyForStart(ctx context.Context, fl *crew) error {
	if err := ensurePlugin(fl.Dirs); err != nil {
		return fmt.Errorf("could not write skein's plugin: %w", err)
	}
	if err := registerFor(fl.Dirs, fl.Roster); err != nil { //nolint:contextcheck // the registry bounds its own wait on the Engine
		return fmt.Errorf("could not register %s: %w", fl.Roster.Project, err)
	}
	dropOldUnit(ctx, fl.Roster.Project)
	f := rosterPolicy(fl.Tree, writesFloor(fl.Dirs))
	if f == nil || !f.Writes && !con.DryRun() { // it writes none, and init, doctor and a dry run say so: not each start
		return nil
	}
	sayYours(floorSteps(f))
	return nil
}

// nameFree is nil where the fleet at file may take the name project, asked
// before anything is written: another fleet's name is refused, and so is one
// the registry could not be read for (R5). A dry run with the Engine down
// goes on, and its register line says the registry was not read. On a machine
// with no Engine's program there is no registry to ask (noEngineAt).
func nameFree(d paths.Dirs, project, file string) error {
	if noEngineAt(d) != "" {
		return nil
	}
	look := registry.LookupToWrite
	if con.DryRun() {
		look = registry.Lookup
	}
	e, ok, err := look(d, project)
	switch {
	case err != nil && con.DryRun() && errors.Is(err, spec.ErrEngineDown):
		return nil
	case err != nil:
		return fmt.Errorf("nothing is written: whether another fleet here is called %s could not be read: %w", project, err)
	case ok:
		return nameTaken(e, file)
	}
	return nil
}

// registerFor puts f's project in the machine's registry, which the
// hook reads it through, so a session skein starts is briefed: a Change, so
// a dry run says it would, and says a refusal the real run would make. The
// name is always the one f's own file holds.
func registerFor(d paths.Dirs, f *formation.Formation) error {
	abs, unread := rosterPath(f), ""
	switch e, ok, err := registry.Lookup(d, f.Project); {
	case err != nil && con.DryRun() && errors.Is(err, spec.ErrEngineDown):
		unread = ", unless it is there already: the Engine is down, so the registry was not read"
	case err != nil && con.DryRun():
		return err // a write reads the rows after it starts the Engine (registry.Up)
	case err == nil && ok && e.File == abs:
		return nil
	case err == nil && ok && nameTaken(e, abs) != nil:
		return nameTaken(e, abs)
	}
	con.Change("register %s  %s, in the machine's database%s", f.Project, ui.Name(abs), unread)
	if con.DryRun() {
		return nil
	}
	_, err := registry.Register(d, f.Project, abs, time.Now())
	return err
}

// nameTaken is why the fleet at file can't take e's name, nil where it can:
// two fleets of one name would share a state folder. A row whose file is gone
// holds no name.
func nameTaken(e registry.Entry, file string) error {
	if e.File == file {
		return nil
	}
	if _, err := os.Stat(e.File); errors.Is(err, fs.ErrNotExist) {
		return nil // one that can't be read is still there
	}
	return fmt.Errorf("a fleet called %s is registered already, at %s: give this one another name, or %s %s first",
		e.Name, e.File, names.Expand(names.Tool+" {forget}"), e.Name)
}

// dropOldUnit removes project's own watch unit from before the Engine, whose
// rounds the Engine's worker makes now: the unit runs a command skein no
// longer has at every login. Only a unit that runs skein is one, one that
// can't be read is left, and a failure is said and stops no start.
func dropOldUnit(ctx context.Context, project string) {
	if !loginServiceHere {
		return
	}
	l := launchd()
	label := l.Label(project)
	units, err := l.Units()
	if err != nil || label == l.EngineLabel() || !slices.Contains(units, label) {
		return // no unit is found there, and doctor says what it can't read
	}
	program := ""
	path, err := l.UnitFile(label)
	if err == nil {
		program, err = l.UnitProgram(path)
	}
	if err != nil {
		con.Info("%s", con.Attn(label+" is left as it is: what it runs could not be read: "+err.Error()))
		return
	}
	if proc.LocalProgramName(program) != names.Tool {
		return
	}
	con.Change("remove %s  %s's own unit from before the Engine, which does its work now", label, project)
	if con.DryRun() {
		return
	}
	if err := l.Remove(ctx, label); err != nil {
		con.Info("%s", con.Attn("could not remove "+label+": "+err.Error()))
	}
}
