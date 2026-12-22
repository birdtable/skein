package cmd

import (
	"strings"
	"testing"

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
func TestWhatEachLineDoesToTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and con.DryRun()
	p := newProject(t, asleepRoster)
	d := envDirs(t)
	owned := spec.EngineFleet{Name: "acme", File: p.file}
	for _, line := range []struct {
		typed         string
		run           func() int
		stops, starts int
	}{
		{typed: "engine stop", run: func() int { return engineStop(t.Context(), d, "", false, EngineStopOptions{}) }, stops: 1},
		{typed: "engine restart", run: func() int { return engineStop(t.Context(), d, "", true, EngineStopOptions{}) }, stops: 1, starts: 1},
		{typed: "start hub", run: func() int { startsFleet(StartOptions{File: p.file}); return 0 }},
		{typed: "stop hub", run: func() int { stopsFleet(StopOptions{File: p.file, Names: []string{"hub"}}); return 0 }},
		{typed: "stop --all", run: func() int { stopsFleet(StopOptions{File: p.file, All: true}); return 0 }},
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
		out, code := capture(t, func() int { return engineStop(t.Context(), d, "hub", again, EngineStopOptions{}) })
		if code != ending.Code(ending.Refused) || len(door.sent) != 0 || door.ups != 0 {
			t.Errorf("an agent, restart %v: exit %d, %d stops, %d asks:\n%s", again, code, len(door.sent), door.ups, out)
		}
	}
}

// engine stop is refused while an agent runs, naming it, whether or not
// the Engine keeps its fleet; --with-agents off a terminal asks for --yes,
// and a dry run names what it would stop. None of them stops anything. A
// restart is not refused.
//
// What it costs when this fails: the Engine goes while agents work, and
// every tool call of theirs is refused.
func TestEngineStopIsRefusedWhileAgentsRun(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and con.DryRun()
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "idle"})
	noGates(t)
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name string
		o    EngineStopOptions
		dry  bool
		code int
		say  string
	}{
		{name: "no flag", code: ending.Code(ending.Refused), say: "agents run: acme's builder"},
		{name: "with agents, dry", o: EngineStopOptions{WithAgents: true}, dry: true, say: "acme's builder, then the Engine"},
		{name: "with agents, no terminal", o: EngineStopOptions{WithAgents: true}, code: ending.Code(ending.Usage), say: "pass --yes"},
		{name: "both", o: EngineStopOptions{Park: true, WithAgents: true}, code: ending.Code(ending.Usage), say: "not both"},
	} {
		t.Run(c.name, func(t *testing.T) {
			door := stopDoor(spec.EngineFleet{Name: "acme", File: p.file})
			engineHere(t, door, &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseRunning}})
			dryRun(t, c.dry)
			out, code := capture(t, func() int { return engineStop(t.Context(), envDirs(t), "", false, c.o) })
			if code != c.code || len(door.sent) != 0 || p.closes() != 0 || !strings.Contains(out, c.say) {
				t.Errorf("exit %d, %d Commands, %d closes; want %d and none, saying %q:\n%s", code, len(door.sent), p.closes(), c.code, c.say, out)
			}
		})
	}
}
