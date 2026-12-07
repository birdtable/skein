package cmd

import (
	"errors"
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
	swap(t, &RunEngine, func(p, _ string, _ []string) (int, error) {
		ran = append(ran, p)
		if fail != nil {
			return 0, fail
		}
		door.upAt = door.ups + 1
		return 42, nil
	})
	return &ran
}

// An Engine that can't be brought up says what failed and how to start it
// by hand: its program not beside skein (what a release carries), a start
// that failed, or a start it never answered after; and a Command nothing
// took is refused, not ready, while the Engine is down, where with an
// Engine that answered it is the command's own round.
//
// What it costs when this fails: a command with no Engine runs its own
// round, holding the round lock the Engine's worker waits on, or refuses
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
			swap(t, &RunEngine, func(p, _ string, _ []string) (int, error) { *ran = append(*ran, p); return 42, nil })
			return ran
		}, "skein-engine does not answer on its socket", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			door := &fakeDoor{}
			engineHere(t, door, &fakeEngineUnit{})
			ran := c.setup(t, door)
			err := bringUp(t.Context(), d, door)
			if !errors.Is(err, spec.ErrEngineDown) || len(*ran) != c.runs {
				t.Fatalf("bringUp: %v, programs run %v, want ErrEngineDown and %d runs", err, *ran, c.runs)
			}
			says(t, "the refusal", err.Error(), c.says, "Start it: skein engine start")
			applied := false
			out, code := capture(t, func() int { return alone(err, "own round", func() int { applied = true; return 0 }) })
			if applied || ending.KindOf(code) != ending.NotReady || !strings.Contains(out, "Start it: skein engine start") {
				t.Errorf("alone with the Engine down: applied %v, exit %d, said:\n%s", applied, code, out)
			}
		})
	}
	t.Run("an Engine with no worker", func(t *testing.T) {
		applied := false
		out, _ := capture(t, func() int { return alone(nil, "own round", func() int { applied = true; return 0 }) })
		if !applied || !strings.Contains(out, "own round") {
			t.Errorf("an Engine that answered with no worker: applied %v, said %q", applied, out)
		}
	})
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
	swap(t, &RunEngine, func(p, log string, env []string) (int, error) { door.applyErr = nil; return started(p, log, env) })
	var handed int
	capture(t, func() int {
		_, h, err := handUp(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, door, spec.EngineCommand{Command: "park"}, 1)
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
// program beside skein, and its dry run starts nothing (R1); up --apply
// --watch stops an Engine that runs with no unit before it loads the
// unit's, so one Engine runs, under the unit.
//
// What it costs when this fails: an Engine a command started can't be
// started again by hand, or a later up --watch leaves its unit failing on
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
	t.Run("up --watch", func(t *testing.T) { //nolint:paralleltest // serial: as its test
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
		swap(t, &launchdHere, true)
		if w := looseEngine(t.Context(), d); len(w) != 1 || !strings.Contains(w[0], "not kept up at login: skein up --apply --watch keeps it") {
			t.Errorf("doctor with an Engine and no unit: %q", w)
		}
		engineHere(t, &fakeDoor{upAt: 1}, &fakeEngineUnit{job: spec.ServiceJob{Installed: true}})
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
