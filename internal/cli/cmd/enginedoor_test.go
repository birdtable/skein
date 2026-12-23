package cmd

import (
	"context"
	"errors"
	"fmt"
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
	return spec.EngineFleets{Contract: spec.DoorVersion}, nil
}

// fakeEngineUnit is the service with the Engine's unit as a test sets it,
// its starts counted; any other call is not the test's and panics.
type fakeEngineUnit struct {
	spec.Service
	job      spec.ServiceJob
	stateErr error
	startErr error
	starts   int
	door     *fakeDoor
	manager  spec.ServiceManager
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
	return nil
}

func (f *fakeEngineUnit) Manager() spec.ServiceManager { return f.manager }

func (f *fakeEngineUnit) Enable(context.Context, spec.ServiceUnit) error {
	f.wrote = "enable"
	return nil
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
func TestAPersonsCommandStartsTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, launchdHere and con.DryRun()
	swap(t, &launchdHere, true) // the unit is the fake's, whatever system this is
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
		says(t, "the dry run", out, "would start", "dev.skein.engine", "the Engine, which does not answer on its socket") // the unit --apply starts it through
	})
	t.Run("not installed", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		door, unit := &fakeDoor{}, &fakeEngineUnit{}
		ran := programHere(t, door, nil)
		out, got, down := run(t, door, unit, false)
		if got == nil || down != nil || unit.starts != 0 || len(*ran) != 1 {
			t.Errorf("no unit: door %v, down %v, %d unit starts, programs run %v, want the program once", got, down, unit.starts, *ran)
		}
		says(t, "no unit", out, "started skein-engine as process 42, not kept up at login: skein fleet start --apply --watch keeps it", "skein engine stop --apply stops it")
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

// A plain up --apply makes one round and hands the Engine no fleet: no own
// request and no line of the Engine's list, though it finds the Engine up.
// Only up --apply --watch hands the fleet over, onto the Engine's list.
// stop --all tells the Engine to let the fleet go, and its dry run sends
// nothing.
//
// What it costs when this fails: a person's one round leaves the fleet to
// the Engine, which goes on starting agents that person meant to run once.
func TestOnlyUpWatchHandsTheFleetToTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, launchdHere and con.DryRun()
	p := newAsleepProject(t)
	service := launchd
	door, unit := &fakeDoor{upAt: 1}, &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseRunning}}
	engineHere(t, door, unit)
	swap(t, &launchdHere, false) // up --watch hands over onto the Engine's list here, never through the machine's launchctl
	runsAs(t, skeinIn(t, isolate.TempDir(t)))

	dryRun(t, true)
	capture(t, func() int { return Stop(StopOptions{File: p.file, All: true}) })
	if len(door.letGo) != 0 {
		t.Fatalf("a dry run sent let-go %v", door.letGo)
	}
	door.owned = []spec.EngineFleet{{Name: "acme", File: p.file}}
	out, _ := capture(t, func() int { return Stop(StopOptions{File: p.file, All: true}) })
	door.owned = nil
	if says(t, "stop --all, dry, of a fleet the Engine keeps", out, "would take", "acme off the Engine"); len(door.letGo) != 0 {
		t.Fatalf("a dry run sent let-go %v", door.letGo)
	}

	dryRun(t, false)
	door.applied = func(spec.EngineCommand) (spec.EngineApplied, bool) { return spec.EngineApplied{}, true } // the round's own Command, done
	var code int
	out, code = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	door.applied = nil
	if code != 0 || len(door.own) != 0 || len(handed(t)) != 0 || strings.Contains(out, "the Engine owns") {
		t.Fatalf("up --apply, exit %d, sent own %v, listed %v: want one round and nothing handed over:\n%s", code, door.own, handed(t), out)
	}
	swap(t, &launchd, service) // --watch reads the unit's path for the fleet's environment, which the fake unit has none of
	out, code = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) })
	if got := handed(t); code != 0 || len(got) != 1 || got[0].Name != "acme" || got[0].File != realOf(t, p.file) {
		t.Fatalf("up --apply --watch, exit %d, listed %v: want acme handed over:\n%s", code, got, out)
	}
	out, _ = capture(t, func() int { return Stop(StopOptions{File: p.file, All: true}) })
	if len(door.letGo) != 1 || door.letGo[0] != "acme" {
		t.Fatalf("stop --all sent let-go %v, want acme:\n%s", door.letGo, out)
	}
	says(t, "stop --all", out, "the Engine let acme go")
	capture(t, func() int { return Stop(StopOptions{File: p.file, Team: "nope"}) })
	if len(door.letGo) != 1 {
		t.Errorf("a stop of a team sent let-go %v", door.letGo)
	}
}
