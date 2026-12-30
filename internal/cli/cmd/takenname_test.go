package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/initfleet"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// otherAcme registers a fleet called acme whose roster is in another folder,
// and is that roster.
func otherAcme(t *testing.T, d paths.Dirs) string {
	t.Helper()
	other := filepath.Join(isolate.TempDir(t), formation.FileName)
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(d, "acme", other, time.Now()); err != nil {
		t.Fatal(err)
	}
	return other
}

// newFolder is an empty folder called acme.
func newFolder(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(isolate.TempDir(t), "acme")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	return dir
}

// empty fails t where dir holds anything.
func empty(t *testing.T, dir string) {
	t.Helper()
	if held, err := os.ReadDir(dir); err != nil || len(held) > 0 {
		t.Errorf("%s holds %v, %v: something was written before the refusal", dir, held, err)
	}
}

// A new fleet's name is judged before its first file is written, in the app
// as in fleet init: one another fleet here has is refused, naming that
// fleet's roster, and so is one that can't be judged because the registry is
// not read. fleet init starts the Engine to read it.
//
// What it costs when this fails: a person is told the name is taken with a
// skein.toml already in their repo, which the next init then finds there.
func TestATakenNameIsRefusedBeforeAWrite(t *testing.T) { //nolint:paralleltest // serial: the folders are the environment's, and it swaps registry.Up and Runnable
	freshMachine(t)
	dryRun(t, false)
	d := envDirs(t)
	rows := projectfake.Wire(t, d.State)
	ready := func(context.Context, []string, time.Duration) (string, string, int, error) {
		t.Error("the machine is made ready for a fleet that was refused")
		return "", "", 0, errors.New("made ready for a refused fleet")
	}
	refused := func(t *testing.T, want string) {
		t.Helper()
		dir := newFolder(t)
		mk := makerFor(d, ready)
		if _, _, err := mk.Check(initfleet.Ask{Dir: dir}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the app takes the folder: %v", err)
		}
		if _, err := mk.Apply(t.Context(), initfleet.Ask{Dir: dir}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the app's fleet ends %v, not on %q", err, want)
		}
		empty(t, dir)
	}
	other := otherAcme(t, d)
	refused(t, other)
	dir := newFolder(t)
	out, code := capture(t, func() int { return Init(t.Context(), InitOptions{Dir: dir, Team: 1, Pin: initfleet.DefaultPin}) })
	if code == 0 || !strings.Contains(strings.Join(strings.Fields(out), ""), strings.Join(strings.Fields(other), "")) {
		t.Errorf("fleet init took a taken name, exit %d:\n%s", code, out)
	}
	empty(t, dir)

	rows.Down = fmt.Errorf("no answer: %w", spec.ErrEngineDown)
	refused(t, "the Engine is down")
	swap(t, &Runnable, func(string) bool { return true }) // the Engine's program is here, and doesn't start
	swap(t, &registry.Up, func(context.Context, paths.Dirs) error { return errors.New("it can't start here") })
	out, code = capture(t, func() int { return Init(t.Context(), InitOptions{Dir: dir, Team: 1, Pin: initfleet.DefaultPin}) })
	if code == 0 {
		t.Errorf("fleet init wrote with the registry unread:\n%s", out)
	}
	says(t, "fleet init with no Engine", out, "nothing is written", "it can't start here")
	empty(t, dir)
	registry.Up = func(context.Context, paths.Dirs) error { rows.Down = nil; return nil }
	out, code = capture(t, func() int { return Init(t.Context(), InitOptions{Dir: dir, Team: 1, Pin: initfleet.DefaultPin}) })
	if code == 0 {
		t.Errorf("fleet init took a taken name once the Engine was up:\n%s", out)
	}
	says(t, "fleet init once the Engine is up", out, "is registered already")
	empty(t, dir)
}

// On a machine with skein alone, as go install leaves it, fleet init writes the
// roster and ends well: it says the Engine's program is missing, where it goes
// and that fleet start registers the fleet, which a start then does. Its dry run
// says the same step, and never that the fleet would be registered.
//
// What it costs when this fails: a person's first command writes their
// skein.toml and ends red, and a script takes the fleet for not made.
func TestInitWithNoEnginesProgramWritesTheRoster(t *testing.T) { //nolint:paralleltest // serial: the folders are the environment's, and it swaps registry.Up and Runnable
	freshMachine(t)
	d := envDirs(t)
	rows := projectfake.Wire(t, d.State)
	rows.Down = fmt.Errorf("no answer: %w", spec.ErrEngineDown)
	swap(t, &registry.Up, func(context.Context, paths.Dirs) error {
		t.Error("a start of an Engine that is not there was tried")
		return spec.ErrEngineDown
	})
	swap(t, &Runnable, func(string) bool { return false })
	dir := newFolder(t)
	run := func(dry bool) string {
		t.Helper()
		dryRun(t, dry)
		out, code := capture(t, func() int { return Init(t.Context(), InitOptions{Dir: dir, Team: 1, Pin: initfleet.DefaultPin}) })
		if code != 0 {
			t.Errorf("exit %d (dry %v):\n%s", code, dry, out)
		}
		says(t, "fleet init with no Engine's program", out, "skein-engine is not there", "acme is not registered yet", "skein fleet start does it then")
		if strings.Contains(out, "register   ") {
			t.Errorf("it says it registers acme (dry %v):\n%s", dry, out)
		}
		return out
	}
	run(true)
	empty(t, dir)
	says(t, "fleet init with no Engine's program", run(false), "wrote skein.toml", "needs you")

	Runnable = func(string) bool { return true }
	rows.Down = nil
	fl, code := startFleet(t.Context(), filepath.Join(dir, formation.FileName))
	if code != 0 {
		t.Fatalf("the fleet init wrote does not load: exit %d", code)
	}
	if out, code := capture(t, func() int { return exitOf(readyForStart(t.Context(), fl)) }); code != 0 {
		t.Fatalf("a start with the Engine there: exit %d:\n%s", code, out)
	}
	if e, ok, err := registry.Lookup(d, "acme"); !ok || err != nil || e.File != rosterPath(fl.Roster) {
		t.Errorf("a start registered %+v, %v, %v", e, ok, err)
	}
}

// oldUnits is a login service of units, each by its label with the program it
// runs, on any system. A unit whose program is "" can't be read.
type oldUnits struct {
	fakeEngineUnit
	runs map[string]string
}

func (o *oldUnits) Units() ([]string, error) {
	var out []string
	for label := range o.runs {
		out = append(out, label)
	}
	return out, nil
}

func (*oldUnits) UnitFile(label string) (string, error) { return label, nil }

func (o *oldUnits) UnitProgram(path string) (string, error) {
	if o.runs[path] == "" {
		return "", errors.New("the file is not a unit's")
	}
	return o.runs[path], nil
}

func (o *oldUnits) Remove(_ context.Context, label string) error {
	delete(o.runs, label)
	return nil
}

// A start takes away its fleet's old watch unit only once the fleet is
// registered: under a name another fleet has it is refused with that fleet's
// unit in place. A unit that runs another program stays, and one that can't
// be read stays and is said.
//
// What it costs when this fails: starting a second fleet of one name takes
// the first one's login item away and is then refused, or skein removes a
// unit a person made.
func TestAStartRefusedForItsNameLeavesTheOldUnit(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment, and it swaps the login service
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	d := envDirs(t)
	swap(t, &loginServiceHere, true)
	dryRun(t, false)
	unit := "dev.skein.acme"
	units := &oldUnits{runs: map[string]string{unit: "/opt/skein/bin/skein"}}
	swap(t, &launchd, func() spec.Service { return units })
	fl, code := startFleet(t.Context(), p.file)
	if code != 0 {
		t.Fatalf("the fleet did not load: exit %d", code)
	}
	if _, err := registry.Forget(d, "acme"); err != nil {
		t.Fatal(err)
	}
	other := otherAcme(t, d)
	start := func() (string, int) {
		return capture(t, func() int { return exitOf(readyForStart(t.Context(), fl)) })
	}
	if out, code := start(); code == 0 || units.runs[unit] == "" {
		t.Fatalf("exit %d, and the units are %v:\n%s", code, units.runs, out)
	}
	if err := os.Remove(other); err != nil { // its name is free now
		t.Fatal(err)
	}
	units.runs[unit] = "/usr/bin/backup"
	if out, code := start(); code != 0 || units.runs[unit] == "" || strings.Contains(out, unit) {
		t.Errorf("a unit skein did not write: exit %d, %v:\n%s", code, units.runs, out)
	}
	units.runs[unit] = ""
	if out, code := start(); code != 0 || len(units.runs) != 1 || !strings.Contains(out, unit+" is left as it is") {
		t.Errorf("a unit that can't be read: exit %d, %v:\n%s", code, units.runs, out)
	}
	units.runs[unit] = "/opt/skein/bin/skein"
	if out, code := start(); code != 0 || len(units.runs) != 0 {
		t.Errorf("its own old unit: exit %d, %v:\n%s", code, units.runs, out)
	}
}

// Where machine.toml does not have skein write the policy floor, a start's
// dry run says what skein would write and where, as fleet init does, and a
// start that writes none says nothing of it.
//
// What it costs when this fails: a person on a second machine, who never runs
// init, is not told the floor is missing.
func TestAStartsDryRunSaysTheFloorAsInitDoes(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment, and it swaps the system and the dry run
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &loginServiceHere, true)
	swap(t, &systemdHere, false)
	swap(t, &launchd, func() spec.Service { return &oldUnits{} })
	fl, code := startFleet(t.Context(), p.file)
	if code != 0 {
		t.Fatalf("the fleet did not load: exit %d", code)
	}
	dryRun(t, true)
	out, _ := capture(t, func() int { return exitOf(readyForStart(t.Context(), fl)) })
	says(t, "a start's dry run", out, "floor", "skein would write the", "[floor] write = true")
	con.SetDryRun(false)
	if out, _ := capture(t, func() int { return exitOf(readyForStart(t.Context(), fl)) }); strings.Contains(out, "floor") {
		t.Errorf("a start that writes no floor speaks of it:\n%s", out)
	}
}
