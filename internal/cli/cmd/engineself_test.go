package cmd

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// programHere puts a stand-in for the Engine's program beside skein for t
// and wires its start: each start is recorded, and with fail unset door
// answers from its next call on. It is the programs started.
func programHere(t *testing.T, door *fakeDoor, fail error) *[]string {
	t.Helper()
	program := filepath.Join(isolate.TempDir(t), "skein-engine")
	swap(t, &EngineBeside, func(string) string { return program })
	swap(t, &Runnable, func(string) bool { return true })
	var ran []string
	swap(t, &RunEngine, func(p, _ string, _ []string) (spec.EngineStarted, error) {
		ran = append(ran, p)
		if fail != nil {
			return spec.EngineStarted{}, fail
		}
		door.upAt = door.ups + 1
		return spec.EngineStarted{PID: 42}, nil
	})
	return &ran
}

// serviceHere has this machine run the Engine under a login service, whatever
// system it is.
func serviceHere(t *testing.T) {
	t.Helper()
	swap(t, &loginServiceHere, true)
}

// Where the login service's unit can't be read, a plain no from the service
// starts the program beside skein and says that start at login is off and
// why; a service that may run and could not be asked starts nothing, and says
// what a person does; and so does any other failure, without those words.
//
// What it costs when this fails: a container or a bare login has no Engine
// though one could run, or one is started beside the login service's own.
func TestAStartFollowsWhatTheLoginServiceAnswers(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, Runnable and RunEngine
	d := paths.Dirs{State: isolate.TempDir(t)}
	dryRun(t, false)
	for _, c := range []struct { //nolint:paralleltest // serial: as its test
		name        string
		err         error
		runs, code  int
		says, lacks string
	}{
		{"none runs", fmt.Errorf("%w: no bus", spec.ErrNoLoginService), 1, 0, "start at login is off: no login service runs for this account: no bus", "sign in to the account"},
		{"can't tell", fmt.Errorf("%w: its socket is there", spec.ErrLoginServiceUnread), 0, ending.Code(ending.Failed), "sign in to the account itself", "start at login is off"},
		{"another failure", errors.New("exit 5"), 0, ending.Code(ending.Failed), "exit 5", "sign in to the account"},
	} {
		t.Run(c.name, func(t *testing.T) {
			door := &fakeDoor{}
			engineHere(t, door, &fakeEngineUnit{stateErr: c.err})
			serviceHere(t)
			ran := programHere(t, door, nil)
			out, code := capture(t, func() int { return engineStart(t.Context(), d, "") })
			out = strings.Join(strings.Fields(out), " ")
			if code != c.code || len(*ran) != c.runs || !strings.Contains(out, c.says) || strings.Contains(out, c.lacks) {
				t.Errorf("engine start: exit %d, programs run %v, want %d and %d runs, saying %q and not %q:\n%s", code, *ran, c.code, c.runs, c.says, c.lacks, out)
			}
			door = &fakeDoor{}
			engineHere(t, door, &fakeEngineUnit{stateErr: c.err})
			ran = programHere(t, door, nil)
			capture(t, func() int {
				if err := BringUp(t.Context(), d, door); (err == nil) != (c.runs == 1) || len(*ran) != c.runs || err != nil && !strings.Contains(err.Error(), c.says) {
					t.Errorf("a command's own start: %v, programs run %v, want %d runs", err, *ran, c.runs)
				}
				return 0
			})
		})
	}
}

// An Engine that can't be brought up says what failed and how to start it
// by hand: its program not beside skein (what a release carries), a start
// that failed, or a start it never answered after; and a Command nothing
// took is refused, not ready, while the Engine is down.
//
// What it costs when this fails: a command with no Engine runs its own
// round beside the Engine's worker, or refuses
// without saying how to start the Engine.
func TestAnEngineThatCantBeBroughtUpRefuses(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, Runnable and RunEngine
	d := paths.Dirs{State: isolate.TempDir(t)}
	for _, c := range []struct { //nolint:paralleltest // serial: its cases swap what the test does

		name  string
		setup func(t *testing.T, door *fakeDoor) *[]string
		says  string
		runs  int
	}{
		{"no program", func(t *testing.T, door *fakeDoor) *[]string {
			t.Helper()
			ran := programHere(t, door, nil)
			swap(t, &Runnable, func(string) bool { return false })
			return ran
		}, "skein-engine is not at", 0},
		{"a start that failed", func(t *testing.T, door *fakeDoor) *[]string {
			t.Helper()
			return programHere(t, door, errors.New("exec format error"))
		}, "exec format error", 1},
		{"never answered", func(t *testing.T, door *fakeDoor) *[]string {
			t.Helper()
			ran := programHere(t, door, nil)
			swap(t, &RunEngine, func(p, _ string, _ []string) (spec.EngineStarted, error) {
				*ran = append(*ran, p)
				return spec.EngineStarted{PID: 42}, nil
			})
			return ran
		}, "skein-engine does not answer on its socket", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			door := &fakeDoor{}
			engineHere(t, door, &fakeEngineUnit{})
			ran := c.setup(t, door)
			err := BringUp(t.Context(), d, door)
			if !errors.Is(err, spec.ErrEngineDown) || len(*ran) != c.runs {
				t.Fatalf("bringUp: %v, programs run %v, want ErrEngineDown and %d runs", err, *ran, c.runs)
			}
			says(t, "the refusal", err.Error(), c.says, "Start it: skein engine start")
			out, code := capture(t, func() int { return engineDown(err) })
			if ending.KindOf(code) != ending.NotReady || !strings.Contains(out, "Start it: skein engine start") {
				t.Errorf("the refusal with the Engine down: exit %d, said:\n%s", code, out)
			}
		})
	}
}

// An Engine whose unit may still start it past the wait is restarting to
// the command that waited: it says no start by hand, which would run beside
// the unit's.
//
// What it costs when this fails: a person starts a second Engine, or goes
// back a release, while the first is about to come up.
func TestAnEngineItsUnitMayStillStartIsRestarting(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and loginServiceHere
	swap(t, &loginServiceHere, true)
	door := &waitDoor{fakeDoor: &fakeDoor{}, never: true}
	unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
	engineHere(t, door.fakeDoor, unit)
	var err error
	out, _ := capture(t, func() int {
		err = BringUp(t.Context(), paths.Dirs{State: isolate.TempDir(t), Config: isolate.TempDir(t)}, door)
		return 0
	})
	if !errors.Is(err, spec.ErrEngineRestarting) || strings.Contains(err.Error(), "Start it:") || unit.starts != 1 {
		t.Errorf("%d starts: %v", unit.starts, err)
	}
	says(t, "the wait", out, "waiting for dev.skein.engine")
}

// A Command handed while the Engine is down starts the Engine, then is
// handed again and done by its worker, once.
//
// What it costs when this fails: a person's start, park or run with the
// Engine down refuses where starting the Engine would have done it.
func TestAHandOffStartsTheEngineThenHandsAgain(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, Runnable and RunEngine
	door := &fakeDoor{applyErr: spec.ErrEngineDown}
	door.applied = func(c spec.EngineCommand) (spec.EngineApplied, bool) {
		return spec.EngineApplied{ID: c.ID, Actions: []spec.EngineAction{{Action: c.Command, Outcome: spec.EngineActionDone}}}, true
	}
	engineHere(t, door, &fakeEngineUnit{})
	ran := programHere(t, door, nil)
	started := RunEngine
	swap(t, &RunEngine, func(p, log string, env []string) (spec.EngineStarted, error) {
		door.applyErr = nil
		return started(p, log, env)
	})
	var handed int
	capture(t, func() int {
		fl := &crew{}
		fl.Dirs = paths.Dirs{State: isolate.TempDir(t)}
		_, h, err := handUp(t.Context(), fl, door, spec.EngineCommand{Command: "park"}, 1)
		if err != nil {
			t.Errorf("handUp: %v", err)
		}
		handed = int(h)
		return 0
	})
	if len(*ran) != 1 || len(door.sent) != 2 || handed != int(enginecmd.Done) {
		t.Errorf("programs run %v, Commands sent %d, handed %d: want the Engine started once, and the Command sent again and done", *ran, len(door.sent), handed)
	}
}

// engine start and restart work on an Engine with no unit: start runs the
// program beside skein, and its dry run starts nothing (R1); setup stops an
// Engine that runs with no unit before it loads the unit's, so one Engine runs, under the unit.
//
// What it costs when this fails: an Engine a command started can't be
// started again by hand, or a later setup leaves its unit failing on
// the engine's lock and started again and again.
func TestAnEngineWithNoUnitStartsStopsAndGivesWayToItsUnit(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, Runnable, RunEngine and con.DryRun()
	d := paths.Dirs{State: isolate.TempDir(t)}
	t.Run("start", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		door := &fakeDoor{}
		engineHere(t, door, &fakeEngineUnit{})
		ran := programHere(t, door, nil)
		dryRun(t, true)
		if capture(t, func() int { return engineStart(t.Context(), d, "") }); len(*ran) != 0 {
			t.Fatalf("a dry engine start ran %v", *ran)
		}
		dryRun(t, false)
		out, code := capture(t, func() int { return engineStart(t.Context(), d, "") })
		if code != 0 || len(*ran) != 1 {
			t.Errorf("engine start with no unit: exit %d, programs run %v:\n%s", code, *ran, out)
		}
		says(t, "the start", out, "the Engine is up")
	})
	t.Run("its unit loads", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		door := stopDoor()
		engineHere(t, door, &fakeEngineUnit{})
		dryRun(t, false)
		if out, code := capture(t, func() int { return stopLoose(t.Context(), d, true) }); code != 0 || len(door.sent) != 0 {
			t.Fatalf("an installed unit's Engine was stopped: exit %d, sent %v:\n%s", code, door.sent, out)
		}
		out, code := capture(t, func() int { return stopLoose(t.Context(), d, false) })
		if code != 0 || len(door.sent) != 1 || door.sent[0].Command != spec.EngineCommandStop {
			t.Errorf("an Engine with no unit: exit %d, sent %v, want one stop:\n%s", code, door.sent, out)
		}
		says(t, "the stop", out, "the Engine  it runs with no", "the one loaded now is the one Engine")
	})
	t.Run("doctor", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		engineHere(t, &fakeDoor{upAt: 1}, &fakeEngineUnit{})
		serviceHere(t)
		if w := looseEngine(t.Context(), d); len(w) != 1 || !strings.Contains(w[0], "start at login is off: skein engine enable turns it on") {
			t.Errorf("doctor with an Engine and no unit: %q", w)
		}
		engineHere(t, &fakeDoor{upAt: 1}, &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Enabled: true}})
		if w := looseEngine(t.Context(), d); len(w) != 0 {
			t.Errorf("doctor with the unit's Engine: %q", w)
		}
	})
}

// A stop with the Engine down starts no Engine: it asks for R3's
// stand-down itself, as before the Engine, and says so; its dry run names
// an agent mid turn beside what its worktree holds.
//
// What it costs when this fails: a person can't stop an agent while the
// Engine will not come up, or a stop starts an Engine to stop something.
func TestAStopWithTheEngineDownStandsItDownItself(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, Runnable, RunEngine and con.DryRun()
	p := newProject(t, stopRoster)
	dryRun(t, false)
	door := &fakeDoor{applyErr: spec.ErrEngineDown}
	engineHere(t, door, &fakeEngineUnit{})
	ran := programHere(t, door, nil)
	out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: settleWait}) })
	if code != 0 || len(*ran) != 0 || len(door.sent) != 1 {
		t.Errorf("a stop with the Engine down: exit %d, programs run %v, Commands sent %d, want its own stop and no Engine:\n%s", code, *ran, len(door.sent), out)
	}
	says(t, "the stop", out, "the Engine does not answer, so this command stands builder down itself and starts no Engine")
	dry, _ := capture(t, func() int {
		dryStop(t.Context(), stopping{Name: "builder", Session: "s1", Dir: isolate.TempDir(t)}, contract.Working.MidTurn())
		return 0
	})
	says(t, "the dry run", dry, "builder to stand down  session s1", "it is mid turn now", "its worktree now")
}
