package cmd

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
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
		if c.Command == names.VerbPark {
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
				if m.Command == names.VerbPark {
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

// engine stop --park-first names a session the launcher doesn't hold, one
// whose state is unknown and one held under a name the roster lacks, and
// then parks nothing and stops nothing, dry or not, though another agent
// could be parked. An agent that is down is no reason to refuse.
//
// What it costs when this fails: the Engine stops under a session nothing
// parks or closes, and every tool call in it is refused.
func TestEngineStopParkFirstNamesASessionItWouldLeaveOpen(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and con.DryRun()
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name     string
		sessions map[string]string
		twice    bool
		stray    string
		say      string // "" where the stop goes on
	}{
		{name: "outside the launcher", sessions: map[string]string{"hub": "idle", "solo": "idle"}, say: "solo runs outside skein's launcher (idle)"},
		{name: "outside, mid turn", sessions: map[string]string{"hub": "idle", "solo": "busy"}, say: "solo runs outside skein's launcher (working)"},
		{name: "unknown", sessions: map[string]string{"hub": "idle", "solo": "idle"}, twice: true, say: "solo's state is unknown, so whether a session of it still runs is not known: 2 sessions match this agent"},
		{name: "not in the roster", sessions: map[string]string{"hub": "idle"}, stray: "gone", say: "gone is held by skein's launcher and is no agent of the roster"},
		{name: "down", sessions: map[string]string{"hub": "idle"}},
	} {
		for _, dry := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, dry %v", c.name, dry), func(t *testing.T) {
				p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 5

[agents]
hub  = { kind = "lead", repo = "me/acme" }
solo = { kind = "builder", repo = "me/acme" }
`)
				p.worktree(t, "hub")
				p.worktree(t, "solo")
				p.fake.Hold("acme", "hub")
				if c.stray != "" {
					p.fake.Hold("acme", c.stray)
				}
				p.session(t, c.sessions)
				if c.twice {
					p.again(t, "solo")
				}
				noGates(t)
				if err := os.MkdirAll(envDirs(t).State, 0o700); err != nil { // the Engine that ran made it
					t.Fatal(err)
				}
				door := stopDoor(spec.EngineFleet{Name: "acme", File: p.file})
				withParkWorker(t, door, p.file)
				engineHere(t, door, &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseRunning}})
				dryRun(t, dry)
				out, code := capture(t, func() int { return engineStop(t.Context(), envDirs(t), "", false, EngineStopOptions{Park: true}) })
				if c.say == "" {
					if code != 0 || !dry && p.closes() != 1 {
						t.Errorf("exit %d, %d closes, want hub parked and the Engine stopped:\n%s", code, p.closes(), out)
					}
					return
				}
				if code != ending.Code(ending.Refused) || p.closes() != 0 || len(door.sent) != 0 ||
					!strings.Contains(out, "the Engine was not stopped, and no agent was parked: ") || !strings.Contains(out, c.say) {
					t.Errorf("exit %d, %d closes, %d Commands, want none and %q:\n%s", code, p.closes(), len(door.sent), c.say, out)
				}
			})
		}
	}
}

// again lists a second session in agent's folder, beside the ones session
// listed.
func (p *project) again(t *testing.T, agent string) {
	t.Helper()
	file := filepath.Join(p.claude, "fake-agents.json")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if s["name"] == agent {
			second := maps.Clone(s)
			second["sessionId"], second["pid"] = "22222222-2222-4222-8222-222222222222", os.Getppid()
			list = append(list, second)
			break
		}
	}
	if b, err = json.Marshal(list); err != nil { //nolint:forbidigo // the fake claude's list, a fixture file, not a command's output
		t.Fatal(err)
	}
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
}
