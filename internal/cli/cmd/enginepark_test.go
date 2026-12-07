package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// engine stop --park-first hands the Engine a park of each agent idle at
// its prompt, and its stop only once the parks are applied, and a dry run names the park and does neither; an agent
// mid turn or waiting on a person is named, and nothing is parked or
// stopped. The parks are listed above the stop, the order they come in.
// Without the flag the stop parks nothing, and with the Engine down a
// stop that asked to park first says it parked nothing.
//
// What it costs when this fails: a person who asked for the agents to be
// put away first finds them closed mid turn, or the Engine stopped with
// them still running, or parked when only the stop was asked for.
func TestEngineStopParkFirstParksEachIdleAgentOrStopsNothing(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and con.DryRun()
	park, stop := names.Park, spec.EngineCommandStop
	for _, c := range []struct { //nolint:paralleltest // serial, as the test: each case swaps EngineDoor and the dry run
		name, state string
		park, dry   bool
		down        bool
		code        int
		sent        []string // the Commands the Engine is handed, in order
		say         string
	}{
		{name: "idle, dry", state: "idle", park: true, dry: true, say: "would park       builder  acme's, idle at its prompt"},
		{name: "idle", state: "idle", park: true, sent: []string{park, stop}, say: "the Engine is stopped"},
		{name: "busy", state: "busy", park: true, code: ending.Code(ending.Refused), say: "the Engine was not stopped, and no agent was parked: builder is left running: it is working, not idle at its prompt"},
		{name: "waiting, dry", state: "waiting", park: true, dry: true, code: ending.Code(ending.Refused), say: "the Engine was not stopped, and no agent was parked: builder is left running: it is waiting"},
		{name: "idle, no flag", state: "idle", sent: []string{stop}, say: "the Engine is stopped"},
		{name: "idle, Engine down", state: "idle", park: true, down: true, say: "the Engine is not running, so no agent was parked"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t, parkRoster)
			p.worktree(t, "builder")
			p.fake.Hold("acme", "builder")
			p.session(t, map[string]string{"builder": c.state})
			noGates(t)
			door := stopDoor(spec.EngineFleet{Name: "acme", File: p.file})
			if c.down {
				door.upAt = 0
			}
			engineHere(t, door, &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseRunning}})
			dryRun(t, c.dry)
			out, code := capture(t, func() int { return engineStop(t.Context(), envDirs(t), "", false, c.park) })
			var sent []string
			for _, x := range door.sent {
				sent = append(sent, x.Command)
			}
			if code != c.code || strings.Join(sent, " ") != strings.Join(c.sent, " ") || !strings.Contains(out, c.say) {
				t.Errorf("exit %d, the Engine handed %v; want %d, %v, saying %q:\n%s", code, sent, c.code, c.sent, c.say, out)
			}
			if c.dry && c.code == 0 && (!strings.Contains(out, "skein engine stop --park-first --apply") ||
				strings.Index(out, "park       builder") > strings.Index(out, "stop       the Engine")) {
				t.Errorf("the dry run's line does not park first, or lists the park below the stop:\n%s", out)
			}
		})
	}
}
