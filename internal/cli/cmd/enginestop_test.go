package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stopDoor is a running Engine that does a stop Command, after which its
// socket takes no call.
func stopDoor(owned ...spec.EngineFleet) *fakeDoor {
	door := &fakeDoor{upAt: 1, owned: owned}
	door.applied = func(c spec.EngineCommand) (spec.EngineApplied, bool) {
		if c.Command == spec.EngineCommandStop {
			door.upAt = 0 // a park it is handed leaves it up
		}
		return spec.EngineApplied{ID: c.ID, Actions: []spec.EngineAction{{Action: c.Command, Outcome: spec.EngineActionDone}}}, true
	}
	return door
}

// What each line typed does to the Engine's program: engine stop sends it
// one stop; engine restart one stop, then starts its unit; start, stop of
// an agent and stop --all neither stop it nor touch the unit of one that
// runs; a dry run and an agent's engine stop send it nothing (down is
// TestDownAppliedLeavesTheEngineAndStopsNoAgent, in the acceptance suite).
//
// What it costs when this fails: a line meant for one agent or one fleet
// takes the Engine from every fleet on the machine.
func TestWhatEachLineDoesToTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, launchdHere and con.DryRun()
	p := newProject(t, asleepRoster)
	swap(t, &launchdHere, true) // the unit is the fake's, whatever system this is
	d := envDirs(t)
	if err := os.MkdirAll(d.State, 0o700); err != nil { // the Engine that ran made it
		t.Fatal(err)
	}
	owned := spec.EngineFleet{Name: "acme", File: p.file}
	for _, line := range []struct {
		typed         string
		run           func() int
		stops, starts int
	}{
		{typed: "engine stop", run: func() int { return engineStop(t.Context(), d, "", false, false) }, stops: 1},
		{typed: "engine restart", run: func() int { return engineStop(t.Context(), d, "", true, false) }, stops: 1, starts: 1},
		{typed: "start hub", run: func() int { startsFleet(t.Context(), StartOptions{File: p.file}); return 0 }},
		{typed: "stop hub", run: func() int { stopsFleet(t.Context(), StopOptions{File: p.file, Names: []string{"hub"}}); return 0 }},
		{typed: "stop --all", run: func() int { stopsFleet(t.Context(), StopOptions{File: p.file, All: true}); return 0 }},
	} {
		for _, dry := range []bool{true, false} {
			door := stopDoor(owned)
			unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseRunning}}
			if line.starts > 0 {
				unit.job.Phase = spec.PhaseStopped // as the service reads it after the stop
			}
			engineHere(t, door, unit)
			dryRun(t, dry)
			out, code := capture(t, line.run)
			stops, starts := line.stops, line.starts
			if dry {
				stops, starts = 0, 0
			}
			if len(door.sent) != stops || unit.starts != starts {
				t.Errorf("%s, dry %v: %d stops and %d starts, want %d and %d, exit %d:\n%s",
					line.typed, dry, len(door.sent), unit.starts, stops, starts, code, out)
			}
			if line.stops > 0 {
				for _, want := range []string{"runs acme  hub, builder", "until the Engine is up again, every agent's tool call is refused"} {
					if !strings.Contains(out, want) {
						t.Errorf("%s, dry %v: the plan lacks %q:\n%s", line.typed, dry, want, out)
					}
				}
			}
		}
	}
	door := stopDoor(owned)
	engineHere(t, door, &fakeEngineUnit{})
	dryRun(t, false)
	for _, again := range []bool{false, true} {
		out, code := capture(t, func() int { return engineStop(t.Context(), d, "hub", again, false) })
		if code != ending.Code(ending.Refused) || len(door.sent) != 0 || door.ups != 0 {
			t.Errorf("an agent, restart %v: exit %d, %d stops, %d asks:\n%s", again, code, len(door.sent), door.ups, out)
		}
	}
}

// A stop whose worker is still ending says whose, read from the record the
// Engine leaves, and ends well once the Engine lets its lock go.
//
// What it costs when this fails: a person waits on a stop that says
// nothing, or reads that it failed while the Engine is ending.
func TestAnEngineStopSaysWhichWorkerItWaitsFor(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, EngineTraces and con.DryRun()
	p := newProject(t, asleepRoster)
	d := envDirs(t)
	if err := os.MkdirAll(d.State, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(d.State, spec.EngineLockName)
	held, err := lock.Take(path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	engineHere(t, stopDoor(spec.EngineFleet{Name: "acme", File: p.file}), &fakeEngineUnit{})
	swap(t, &EngineTraces, func(string) spec.EngineTraces {
		return engineLeft{stop: &spec.EngineStop{Ending: []string{"acme"}, Within: 30 * time.Second}}
	})
	dryRun(t, false)
	released := make(chan error, 1)
	time.AfterFunc(2*time.Second, func() { released <- held.Release() })
	out, code := capture(t, func() int { return engineStop(t.Context(), d, "", false, false) })
	if err := <-released; err != nil {
		t.Fatal(err)
	}
	if want := "waiting for acme's worker to end, which the Engine gives up to 30s"; code != 0 || !strings.Contains(out, want) || !strings.Contains(out, "the Engine is stopped until") {
		t.Errorf("exit %d, want 0 and %q:\n%s", code, want, out)
	}
}
