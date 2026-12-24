package cmd

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fakeDoor is the Engine's socket as a test sets it: up from the call
// upAt on (0 never, 1 at once), its requests recorded.
type fakeDoor struct {
	upAt, ups   int
	own, letGo  []string
	ownErr, err error
	owned       []spec.EngineFleet
	refused     map[string]string
	// sent is each Command handed to it; applied, where set, is what its
	// worker did with one, and with none set it has no worker; applyErr is
	// a Command sent whose answer failed.
	sent     []spec.EngineCommand
	applied  func(spec.EngineCommand) (spec.EngineApplied, bool)
	applyErr error
}

func (f *fakeDoor) Apply(_ context.Context, c spec.EngineCommand) (spec.EngineQueued, error) {
	switch {
	case f.applyErr != nil:
		f.sent = append(f.sent, c)
		return spec.EngineQueued{}, f.applyErr
	case f.applied == nil:
		return spec.EngineQueued{}, spec.ErrEngineNoWorker
	}
	c.ID = fmt.Sprintf("c%d", len(f.sent)+1)
	f.sent = append(f.sent, c)
	return spec.EngineQueued{Contract: spec.DoorVersion, ID: c.ID}, nil
}

func (f *fakeDoor) Applied(_ context.Context, id string, _ time.Duration) (spec.EngineApplied, bool, error) {
	for _, c := range f.sent {
		if c.ID == id {
			a, done := f.applied(c)
			a.ID = id
			return a, done, nil
		}
	}
	return spec.EngineApplied{}, false, fmt.Errorf("no Command %s", id)
}

func (f *fakeDoor) Fleets(context.Context) (spec.EngineFleets, error) {
	if f.upAt == 0 {
		return spec.EngineFleets{}, spec.ErrEngineDown
	}
	return spec.EngineFleets{Contract: spec.DoorVersion, Fleets: f.owned, Refused: f.refused}, nil
}

func (f *fakeDoor) Up(context.Context) error {
	f.ups++
	if f.err != nil {
		return f.err
	}
	if f.upAt == 0 || f.ups < f.upAt {
		return spec.ErrEngineDown
	}
	return nil
}

// Await is one Up: the fake answers from the call its unit's start set.
func (f *fakeDoor) Await(ctx context.Context, _ time.Time) error { return f.Up(ctx) }

func (f *fakeDoor) Own(_ context.Context, fl spec.Fleet) (spec.EngineFleets, error) {
	name, file := fl.Name, fl.File
	f.own = append(f.own, name+" "+file)
	return spec.EngineFleets{Contract: spec.DoorVersion}, f.ownErr
}

func (f *fakeDoor) LetGo(_ context.Context, name string) (spec.EngineFleets, error) {
	f.letGo = append(f.letGo, name)
	if f.upAt == 0 {
		return spec.EngineFleets{}, spec.ErrEngineDown
	}
	f.owned = slices.DeleteFunc(slices.Clone(f.owned), func(o spec.EngineFleet) bool { return o.Name == name })
	return spec.EngineFleets{Contract: spec.DoorVersion}, nil
}

// fakeEngineUnit is the service with the Engine's unit as a test sets it,
// its starts counted; any other call is not the test's and panics.
type fakeEngineUnit struct {
	spec.Service
	job      spec.ServiceJob
	stateErr error
	startErr error
	offErr   error // what Install and Enable return
	starts   int
	restarts int
	door     *fakeDoor
	forgets  bool // Ways' ForgetsOff
	wrote    string
	differs  bool
}

func (f *fakeEngineUnit) EngineLabel() string { return "dev.skein.engine" }

func (f *fakeEngineUnit) Label(project string) string { return "dev.skein." + project }

// UnitPath is path as it is: a hand-over's environment reads it for every
// Command, and the fake unit adds no folder to it.
func (f *fakeEngineUnit) UnitPath(_, path string, _ ...string) string { return path }

func (f *fakeEngineUnit) State(context.Context, string) (spec.ServiceJob, error) {
	return f.job, f.stateErr
}

func (f *fakeEngineUnit) UnitFile(label string) (string, error) {
	return "/box/" + label + ".plist", nil
}

func (f *fakeEngineUnit) Unit(spec.ServiceUnit) []byte { return nil }

func (f *fakeEngineUnit) UnitHolds(string, []byte) bool { return !f.differs }

func (f *fakeEngineUnit) Install(context.Context, spec.ServiceUnit) error {
	f.wrote += "install "
	return f.offErr
}

func (f *fakeEngineUnit) Ways() spec.ServiceWays { return spec.ServiceWays{ForgetsOff: f.forgets} }

func (f *fakeEngineUnit) Enable(context.Context, spec.ServiceUnit) error {
	f.wrote = "enable"
	return f.offErr
}

func (f *fakeEngineUnit) Disable(context.Context, string) error {
	f.wrote += "disable"
	return nil
}

func (f *fakeEngineUnit) Start(context.Context, string) error {
	f.starts++
	if f.startErr != nil {
		return f.startErr
	}
	f.door.upAt = f.door.ups + 1 // it answers from the next call on
	return nil
}

func (f *fakeEngineUnit) Restart(ctx context.Context, label string) error {
	f.restarts++
	return f.Start(ctx, label)
}

// engineHere wires door and unit in for t. The test's environment is a
// person's, as testkit.Main gives it: no SKEIN_AGENT, and no unit's name.
func engineHere(t *testing.T, door *fakeDoor, unit *fakeEngineUnit) {
	t.Helper()
	unit.door = door
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
	swap(t, &launchd, func() spec.Service { return unit })
}

// A person's command finds the Engine up and starts nothing; finds it
// down and its unit stopped, and has the service start it, said in one
// line and then how long that took, or says it would in a dry run and starts nothing (R1); finds no
// unit, and starts the program beside skein itself; finds a unit it can't
// read, and is refused, saying why and how to start it (R9); finds a socket
// it can't read, and says so and goes on. An agent's command never asks the
// Engine.
//
// What it costs when this fails: a person's start runs its own round with
// the Engine down, beside the worker's rounds, or waits on an Engine
// nothing started.
func TestAPersonsCommandStartsTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, loginServiceHere and con.DryRun()
	swap(t, &loginServiceHere, true) // the unit is the fake's, whatever system this is
	d := paths.Dirs{State: isolate.TempDir(t)}
	run := func(t *testing.T, door *fakeDoor, unit *fakeEngineUnit, dry bool) (string, spec.EngineDoor, error) {
		t.Helper()
		engineHere(t, door, unit)
		dryRun(t, dry)
		var got spec.EngineDoor
		var down error
		out, _ := capture(t, func() int { got, _, down = wakeEngine(t.Context(), d, "acme", ownRound); return 0 })
		return out, got, down
	}
	t.Run("up", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseRunning}}
		out, got, down := run(t, &fakeDoor{upAt: 1}, unit, false)
		if got == nil || down != nil || unit.starts != 0 || out != "" {
			t.Errorf("an Engine that answers: door %v, down %v, %d starts, said %q", got, down, unit.starts, out)
		}
	})
	t.Run("stopped", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
		out, got, down := run(t, &fakeDoor{}, unit, false)
		if got == nil || down != nil || unit.starts != 1 {
			t.Errorf("a stopped Engine: door %v, down %v, %d starts, want one, said:\n%s", got, down, unit.starts, out)
		}
		said := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		if len(said) != 2 || !strings.HasPrefix(strings.TrimSpace(said[1]), "Engine started (") {
			t.Fatalf("the start: want two lines, the second that the Engine started:\n%s", out)
		}
		says(t, "the start", said[0], "start", "dev.skein.engine", "the Engine, which does not answer on its socket")
	})
	t.Run("dry run", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
		out, got, down := run(t, &fakeDoor{}, unit, true)
		if got != nil || down != nil || unit.starts != 0 {
			t.Errorf("a dry run: door %v, down %v, %d starts, want none", got, down, unit.starts)
		}
		says(t, "the dry run", out, "would start", "dev.skein.engine", "the Engine, which does not answer on its socket") // the unit starts it through
	})
	t.Run("not installed", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		door, unit := &fakeDoor{}, &fakeEngineUnit{}
		ran := programHere(t, door, nil)
		out, got, down := run(t, door, unit, false)
		if got == nil || down != nil || unit.starts != 0 || len(*ran) != 1 {
			t.Errorf("no unit: door %v, down %v, %d unit starts, programs run %v, want the program once", got, down, unit.starts, *ran)
		}
		says(t, "no unit", out, "started skein-engine as process 42, and start at login is off: skein engine enable turns it on", "skein engine stop stops it")
	})
	t.Run("unit unread", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		unit := &fakeEngineUnit{stateErr: errors.New("launchctl: no session")}
		_, got, down := run(t, &fakeDoor{}, unit, false)
		if got != nil || down == nil || unit.starts != 0 {
			t.Fatalf("an unread unit: door %v, down %v, %d starts", got, down, unit.starts)
		}
		says(t, "an unread unit", down.Error(), "whether dev.skein.engine is loaded could not be read: launchctl: no session", "Start it: skein engine start")
	})
	t.Run("socket unread", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
		out, got, down := run(t, &fakeDoor{err: errors.New("skein-engine speaks contract 9")}, unit, false)
		if got != nil || down != nil || unit.starts != 0 {
			t.Errorf("a socket of another contract: door %v, down %v, %d starts", got, down, unit.starts)
		}
		says(t, "another contract", out, "the Engine could not be read", "contract 9")
	})
	t.Run("agent", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		engineHere(t, &fakeDoor{}, &fakeEngineUnit{})
		if doorFor(t.Context(), d, "acme", "hub") != nil || doorFor(t.Context(), d, "acme", "") == nil {
			t.Error("an agent's command has the Engine's door, or a person's has none")
		}
	})
}

// engine enable on macOS writes the unit and loads nothing, so until the next
// login a start is by hand. It never tells a person who just turned start at
// login on that it is off.
//
// What it costs when this fails: a person turns start at login on, reads that
// it is off, and turns it on again.
func TestAStartBeforeTheNextLoginSaysStartAtLoginIsOn(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, loginServiceHere and con.DryRun()
	swap(t, &loginServiceHere, true) // the unit is the fake's, whatever system this is
	d := paths.Dirs{State: isolate.TempDir(t)}
	door, unit := &fakeDoor{}, &fakeEngineUnit{job: spec.ServiceJob{Enabled: true}}
	ran := programHere(t, door, nil)
	engineHere(t, door, unit)
	dryRun(t, false)
	var got spec.EngineDoor
	var down error
	out, _ := capture(t, func() int { got, _, down = wakeEngine(t.Context(), d, "acme", ownRound); return 0 })
	if got == nil || down != nil || unit.starts != 0 || len(*ran) != 1 {
		t.Errorf("a unit not loaded: door %v, down %v, %d unit starts, programs run %v, want the program once", got, down, unit.starts, *ran)
	}
	says(t, "a unit not loaded", out, "is started by dev.skein.engine only from the next login",
		"started skein-engine as process 42, and start at login is on, from the next login; skein engine stop stops it")
	if strings.Contains(out, "start at login is off") || strings.Contains(out, "no login service") {
		t.Errorf("start at login is on, and the start says it is not:\n%s", out)
	}
}
