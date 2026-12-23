package cmd

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// withParkWorker has a fleet's worker apply a park Command sent to door, as
// the Engine does, the parked session gone from claude's list, and leaves
// every other Command to door. What the worker prints is the Engine's, which a
// person never reads, and is left out.
func withParkWorker(t *testing.T, door *fakeDoor, p *project) {
	t.Helper()
	other := door.applied
	door.applied = func(c spec.EngineCommand) (spec.EngineApplied, bool) {
		if c.Command == names.VerbPark {
			var a spec.EngineApplied
			closes := p.closes()
			capture(t, func() int { a = doCommand(t.Context(), cmp.Or(c.File, p.file), c); return 0 })
			if p.closes() > closes {
				p.sessions(t, func(list []map[string]any) []map[string]any {
					return slices.DeleteFunc(list, func(s map[string]any) bool { return s["name"] == c.Args["agent"] })
				})
			}
			return a, true
		}
		return other(c)
	}
}

// engine stop --pause-first parks each agent idle at its prompt before the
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
		{name: "idle, dry", state: "idle", park: true, dry: true, say: "would pause      builder  acme's, idle at its prompt"},
		{name: "idle", state: "idle", park: true, closes: 1, stops: 1, say: "pause      builder  acme's, idle at its prompt"},
		{name: "busy", state: "busy", park: true, code: ending.Code(ending.Refused), say: "the Engine was not stopped, and no agent was paused: builder is left running: it is working, not idle at its prompt"},
		{name: "waiting, dry", state: "waiting", park: true, dry: true, code: ending.Code(ending.Refused), say: "the Engine was not stopped, and no agent was paused: builder is left running: it is waiting"},
		{name: "idle, no flag", state: "idle", code: ending.Code(ending.Refused), say: "1 agent runs. Stop what runs first"},
		{name: "idle, Engine down", state: "idle", park: true, down: true, say: "the Engine is not running, so no agent was paused"},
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
			withParkWorker(t, door, p)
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
			if h, held := heldParked(t); held != (c.closes == 1) || held && h.For != plan.EngineStop {
				t.Errorf("held parked %v, %+v, after %d closes", held, h, p.closes())
			}
			if c.park && c.code == 0 && !c.down && (strings.Count(out, "builder  acme's") != 1 || strings.Contains(out, "the Engine applied it") ||
				strings.Index(out, "pause      builder") > strings.Index(out, "stop       the Engine")) {
				t.Errorf("not one line per park above the stop:\n%s", out)
			}
		})
	}
}

// engine stop --pause-first names a session the launcher doesn't hold, one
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
				withParkWorker(t, door, p)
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
					!strings.Contains(out, "the Engine was not stopped, and no agent was paused: ") || !strings.Contains(out, c.say) {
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
	p.sessions(t, func(list []map[string]any) []map[string]any {
		for _, s := range list {
			if s["name"] == agent {
				second := maps.Clone(s)
				second["sessionId"], second["pid"] = "22222222-2222-4222-8222-222222222222", os.Getppid()
				return append(list, second)
			}
		}
		return list
	})
}

// sessions has the fake claude list what f makes of the sessions it lists.
func (p *project) sessions(t *testing.T, f func([]map[string]any) []map[string]any) {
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
	if b, err = json.Marshal(f(list)); err != nil { //nolint:forbidigo // the fake claude's list, a fixture file, not a command's output
		t.Fatal(err)
	}
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// engine stop --pause-first stops the Engine in one go, though each fleet's
// last park has the Engine let that fleet go: with one fleet and with two.
// One that won't be paused stops nothing more, and so does an agent that runs
// after the parks, which is named and left open. The app's own row, which runs
// the same line, is told each of these for sure.
//
// What it costs when this fails: a person's agents are paused and the Engine
// still runs, refusing for a change the stop itself made; or it stops under an
// agent nobody agreed to stop, whose every tool call is then refused.
func TestEngineStopParkFirstPlansAgainAfterItsParks(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and con.DryRun()
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name   string
		two    bool   // shop's clerk runs too
		wont   string // the agent whose park is refused
		starts string // the agent that starts as builder is parked
		code   int
		parks  int
		stops  int
		says   string
	}{
		{name: "one fleet", parks: 1, stops: 1, says: "the Engine is stopped until skein engine start; 1 agent is paused; skein fleet start starts what this paused"},
		{name: "two fleets", two: true, parks: 2, stops: 1, says: "the Engine is stopped until skein engine start; 2 agents are paused; skein fleet start starts what this paused"},
		{name: "one won't be paused", two: true, wont: "clerk", code: ending.Code(ending.Refused), parks: 1, says: "the Engine was not stopped: clerk was not paused; the agents paused before it stay paused"},
		{name: "one starts in between", starts: "late", code: ending.Code(ending.Refused), parks: 1, says: "the Engine was not stopped: after the pause, acme's late runs"},
	} {
		for _, app := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, by the app %v", c.name, app), func(t *testing.T) {
				roster := parkRoster
				if c.starts != "" {
					roster += "\n[[agent]]\nname = \"" + c.starts + "\"\nrole = \"builder\"\nrepo = \"me/acme\"\nworktree = \"" + c.starts + "\"\n"
				}
				p := newProject(t, roster)
				p.worktree(t, "builder")
				if c.starts != "" {
					p.worktree(t, c.starts)
				}
				p.fake.Hold("acme", "builder")
				p.session(t, map[string]string{"builder": "idle"})
				owned := []spec.EngineFleet{{Name: "acme", File: p.file}}
				if c.two {
					owned = append(owned, spec.EngineFleet{Name: "shop", File: p.shop(t)})
				}
				noGates(t)
				d := envDirs(t)
				if err := os.MkdirAll(d.State, 0o700); err != nil { // the Engine that ran made it
					t.Fatal(err)
				}
				door := stopDoor(owned...)
				withParkWorker(t, door, p)
				parks := door.applied
				door.applied = func(m spec.EngineCommand) (spec.EngineApplied, bool) {
					if m.Command == names.VerbPark && m.Args["agent"] == c.wont {
						return spec.EngineApplied{ID: m.ID, Code: ending.Code(ending.Refused), Actions: []spec.EngineAction{{Action: m.Command, Agent: c.wont, Outcome: spec.EngineActionRefused, Reason: "it is working"}}}, true
					}
					a, done := parks(m)
					if m.Command == names.VerbPark && c.starts != "" {
						p.lists(t, c.starts, filepath.Join(p.home, "agents", c.starts), 7)
						p.fake.Hold("acme", c.starts)
					}
					return a, done
				}
				engineHere(t, door, &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseRunning}})
				dryRun(t, false)
				stop := func() (string, int) {
					return capture(t, func() int { return engineStop(t.Context(), d, "", false, EngineStopOptions{Park: true}) })
				}
				var out string
				var code int
				if app {
					did := appHand{run: func(context.Context, []string, time.Duration) (string, string, int, error) {
						out, code = stop()
						return out, "", code, nil
					}}.Run(t.Context(), names.Argv(names.EngineStop, "--pause-first"))
					if did.OK != (c.code == 0) || did.Unsure || !strings.HasPrefix(did.Says, c.says) {
						t.Errorf("the app is told %+v, not %q for sure", did, c.says)
					}
				} else {
					out, code = stop()
				}
				stops := 0
				for _, m := range door.sent {
					if m.Command == spec.EngineCommandStop {
						stops++
					}
				}
				if code != c.code || p.closes() != c.parks || stops != c.stops || (door.upAt == 0) != (c.stops == 1) || !strings.Contains(out, c.says) {
					t.Errorf("exit %d, %d parked, %d stops sent; want %d, %d, %d, saying %q:\n%s", code, p.closes(), stops, c.code, c.parks, c.stops, c.says, out)
				}
			})
		}
	}
}

// shop writes a second fleet, shop, whose clerk is idle at its prompt, and is
// its file.
func (p *project) shop(t *testing.T) string {
	t.Helper()
	dir := isolate.TempDir(t)
	home, file := filepath.Join(dir, "home"), filepath.Join(dir, "skein.toml")
	if err := os.WriteFile(file, []byte("project = \"shop\"\nskein = \"0.1\"\nhome = '"+home+"'\nlauncher = \"tmux\"\ncap = 5\n\n[agents]\nclerk = { kind = \"builder\", repo = \"me/shop\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(home, "agents", "clerk")
	clitest.Pushed(t, folder)
	p.lists(t, "clerk", folder, 8)
	p.fake.Hold("shop", "clerk")
	return file
}

// lists adds agent's session, idle in folder, to the ones the fake claude
// lists, its id ending on n.
func (p *project) lists(t *testing.T, agent, folder string, n int) {
	t.Helper()
	p.sessions(t, func(list []map[string]any) []map[string]any {
		return append(list, map[string]any{
			"sessionId": fmt.Sprintf("33333333-3333-4333-8333-33333333333%d", n), "pid": alive(),
			"cwd": folder, "name": agent, "kind": "interactive", "status": "idle", "startedAt": 1792500000000,
		})
	})
}

// A pause the worker refuses ends in the caller's terminal on the worker's reason: an agent
// that went back to work, and a read of what runs that failed. Nothing is said to be applied.
//
// What it costs when this fails: a lead that pauses its idle agents reads "it ended refused"
// for each, and stops them instead, a stand-down for each.
func TestARefusedPauseSaysTheWorkersReason(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "busy"})
	dryRun(t, false)
	noGates(t)
	c := spec.EngineCommand{Command: names.VerbPark, Fleet: "acme", Plan: parkPlan("acme", "builder").Digest(), Args: map[string]string{argAgent: "builder"}}
	pause := func() (string, int) {
		t.Helper()
		var a spec.EngineApplied
		capture(t, func() int { a = doCommand(t.Context(), p.file, c); return 0 })
		return capture(t, func() int { return applied(a) })
	}
	if out, code := pause(); code != ending.Code(ending.Refused) || !strings.Contains(out, "not idle at its prompt") || strings.Contains(out, "it ended") || strings.Contains(out, "applied it") {
		t.Errorf("mid turn: exit %d\n%s", code, out)
	}
	gone := errors.New("the socket is gone")
	p.fake.Fail = map[string]error{"listall": gone, "list": gone}
	if out, code := pause(); code != ending.Code(ending.Failed) || !strings.Contains(out, "the socket is gone") || strings.Contains(out, "it ended") {
		t.Errorf("what runs unread: exit %d\n%s", code, out)
	}
}
