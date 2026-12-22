package cmd

import (
	"os"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// withParkWorker has the fleet's worker apply a park Command sent to door,
// as the Engine does, and leaves every other Command to door. What the
// worker prints is the Engine's, which a person never reads, and is left out.
func withParkWorker(t *testing.T, door *fakeDoor, file string) {
	t.Helper()
	other := door.applied
	door.applied = func(c spec.EngineCommand) (spec.EngineApplied, bool) {
		if c.Command == names.Park {
			var a spec.EngineApplied
			capture(t, func() int { a = doCommand(t.Context(), file, c); return 0 })
			return a, true
		}
		return other(c)
	}
}

// engine stop --park-first parks each agent idle at its prompt before the
// Engine stops, and a dry run names the park and does neither; an agent
// mid turn or waiting on a person is named, and nothing is parked or
// stopped. Each park is one line, above the stop, the order they come in.
// Without the flag the stop parks nothing, and with the Engine down a
// stop that asked to park first says it parked nothing.
//
// What it costs when this fails: a person who asked for the agents to be
// put away first finds them closed mid turn, or the Engine stopped with
// them still running, or parked when only the stop was asked for.
func TestEngineStopParkFirstParksEachIdleAgentOrStopsNothing(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and con.DryRun()
	for _, c := range []struct { //nolint:paralleltest // serial, as the test: each case swaps EngineDoor and the dry run
		name, state  string
		park, dry    bool
		down         bool
		code, closes int
		stops        int
		say          string
	}{
		{name: "idle, dry", state: "idle", park: true, dry: true, say: "would park       builder  acme's, idle at its prompt"},
		{name: "idle", state: "idle", park: true, closes: 1, stops: 1, say: "park       builder  acme's, idle at its prompt"},
		{name: "busy", state: "busy", park: true, code: ending.Code(ending.Refused), say: "the Engine was not stopped, and no agent was parked: builder is left running: it is working, not idle at its prompt"},
		{name: "waiting, dry", state: "waiting", park: true, dry: true, code: ending.Code(ending.Refused), say: "the Engine was not stopped, and no agent was parked: builder is left running: it is waiting"},
		{name: "idle, no flag", state: "idle", code: ending.Code(ending.Refused), say: "agents run: acme's builder"},
		{name: "idle, Engine down", state: "idle", park: true, down: true, say: "the Engine is not running, so no agent was parked"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t, parkRoster)
			p.worktree(t, "builder")
			p.fake.Hold("acme", "builder")
			p.session(t, map[string]string{"builder": c.state})
			noGates(t)
			if err := os.MkdirAll(envDirs(t).State, 0o700); err != nil { // the Engine that ran made it
				t.Fatal(err)
			}
			door := stopDoor(spec.EngineFleet{Name: "acme", File: p.file})
			withParkWorker(t, door, p.file)
			if c.down {
				door.upAt = 0
			}
			engineHere(t, door, &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseRunning}})
			dryRun(t, c.dry)
			out, code := capture(t, func() int { return engineStop(t.Context(), envDirs(t), "", false, EngineStopOptions{Park: c.park}) })
			parks := 0
			for _, m := range door.sent {
				if m.Command == names.Park {
					parks++
				}
			}
			stops := len(door.sent) - parks
			if code != c.code || p.closes() != c.closes || parks != c.closes || stops != c.stops || !strings.Contains(out, c.say) {
				t.Errorf("exit %d, %d closes by %d park Commands, %d stops; want %d, %d, %d, saying %q:\n%s", code, p.closes(), parks, stops, c.code, c.closes, c.stops, c.say, out)
			}
			if _, held := heldParked(t); held != (c.closes == 1) {
				t.Errorf("held parked %v after %d closes", held, p.closes())
			}
			if c.park && c.code == 0 && !c.down && (strings.Count(out, "builder  acme's") != 1 || strings.Contains(out, "worker applied") ||
				strings.Index(out, "park       builder") > strings.Index(out, "stop       the Engine")) {
				t.Errorf("not one line per park above the stop:\n%s", out)
			}
			if c.dry && c.code == 0 && !strings.Contains(out, "skein engine stop --park-first --apply") {
				t.Errorf("the dry run's line does not park first:\n%s", out)
			}
		})
	}
}
