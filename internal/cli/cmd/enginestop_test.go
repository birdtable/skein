package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/tooling/ask"
	"github.com/birdtable/skein/internal/tooling/isolate"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// stopDoor is a running Engine that does a stop Command planned of the fleets
// it owns, after which its socket takes no call, and refuses any other as the
// Engine does.
func stopDoor(owned ...spec.EngineFleet) *fakeDoor {
	door := &fakeDoor{upAt: 1, owned: owned}
	door.applied = func(c spec.EngineCommand) (spec.EngineApplied, bool) {
		if c.Command == spec.EngineCommandStop {
			if c.Plan != spec.EngineMachinePlan(door.owned) {
				return spec.EngineApplied{ID: c.ID, Code: ending.Code(ending.NotReady), Actions: []spec.EngineAction{{
					Action: c.Command, Outcome: spec.EngineActionRefused, Reason: "the fleets on this machine changed since the plan, so nothing was stopped",
				}}}, true
			}
			door.upAt = 0 // a park it is handed leaves it up
		}
		return spec.EngineApplied{ID: c.ID, Actions: []spec.EngineAction{{Action: c.Command, Outcome: spec.EngineActionDone}}}, true
	}
	return door
}

// unitHere has the login service's unit be the fake's, whatever system this is.
func unitHere(t *testing.T) {
	t.Helper()
	swap(t, &loginServiceHere, true)
}

// What each line typed does to the Engine's program: engine stop sends it
// one stop; engine restart one stop, then starts its unit; start, stop of
// an agent and stop --all neither stop it nor touch the unit of one that
// runs; a dry run and an agent's engine stop send it nothing (fleet stop is
// TestAFleetStopLeavesTheEngineAndASessionItCannotSettle, in the acceptance
// suite).
//
// What it costs when this fails: a line meant for one agent or one fleet
// takes the Engine from every fleet on the machine.
func TestWhatEachLineDoesToTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, loginServiceHere and con.DryRun()
	p := newProject(t, asleepRoster)
	unitHere(t)
	d := envDirs(t)
	if err := os.MkdirAll(d.State, 0o700); err != nil { // the Engine that ran made it
		t.Fatal(err)
	}
	owned := spec.EngineFleet{Name: "acme", File: p.file}
	list := &memoryFleets{have: []spec.Fleet{{Name: "acme", File: p.file}}}
	swap(t, &Engine.List, func(string) spec.FleetList { return list })
	for _, line := range []struct {
		typed         string
		run           func() int
		stops, starts int
	}{
		{typed: "engine stop", run: func() int { return engineStop(t.Context(), d, "", false, EngineStopOptions{}) }, stops: 1},
		{typed: "engine restart", run: func() int { return engineStop(t.Context(), d, "", true, EngineStopOptions{}) }, stops: 1, starts: 1},
		{typed: "start hub", run: func() int { startsFleet(t.Context(), StartOptions{File: p.file}); return 0 }},
		{typed: "stop hub", run: func() int { startFleet(t.Context(), p.file); return 0 }},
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
				meanwhile := "until the Engine is up again, every agent's tool call is refused"
				if line.starts > 0 {
					meanwhile = "the agents are untouched: they keep running, and a tool call waits up to 10 s for the Engine, then is refused"
				}
				for _, want := range []string{"acme: no agent runs", meanwhile} {
					if strings.Count(out, want) != 1 {
						t.Errorf("%s, dry %v: it does not say %q once:\n%s", line.typed, dry, want, out)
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
// restart is not refused, and closes no agent.
//
// What it costs when this fails: the Engine goes while agents work, and
// every tool call of theirs is refused.
func TestEngineStopIsRefusedWhileAgentsRun(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and con.DryRun()
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "idle"})
	noGates(t)
	unitHere(t)
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name  string
		again bool
		o     EngineStopOptions
		dry   bool
		code  int
		sent  int
		say   string
		cause reasons.Token
	}{
		{name: "no flag", code: ending.Code(ending.Refused), say: "acme/builder             running\n", cause: reasons.CauseAgentsRunning},
		{name: "with agents, dry", o: EngineStopOptions{WithAgents: true}, dry: true, say: "acme's builder, then the Engine"},
		{name: "with agents, no terminal", o: EngineStopOptions{WithAgents: true}, code: ending.Code(ending.Usage), say: "pass --yes", cause: reasons.CauseNeedsYes},
		{name: "both", o: EngineStopOptions{Park: true, WithAgents: true}, code: ending.Code(ending.Usage), say: "not both"},
		{name: "restart", again: true, sent: 1, say: "the agents are untouched"},
	} {
		t.Run(c.name, func(t *testing.T) {
			door := stopDoor(spec.EngineFleet{Name: "acme", File: p.file})
			unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseRunning}}
			if c.again {
				unit.job.Phase = spec.PhaseStopped // as the service reads it after the stop
			}
			engineHere(t, door, unit)
			dryRun(t, c.dry)
			d := envDirs(t)
			if err := os.MkdirAll(d.State, 0o700); err != nil { // the Engine that ran made it
				t.Fatal(err)
			}
			cause, code, out := causeOf(t, func() int { return engineStop(t.Context(), d, "", c.again, c.o) })
			if cause != c.cause {
				t.Errorf("it names %q for its cause, want %q", cause, c.cause)
			}
			if code != c.code || len(door.sent) != c.sent || p.closes() != 0 || !strings.Contains(out, c.say) {
				t.Errorf("exit %d, %d Commands, %d closes; want %d, %d and none, saying %q:\n%s", code, len(door.sent), p.closes(), c.code, c.sent, c.say, out)
			}
		})
	}
}

// --with-agents asks for the word stop before it stands agents down, stands none
// down where one runs outside its launcher, and says the Engine is still
// up where a stand-down fails.
//
// What it costs when this fails: agents are stopped on no word, or a
// person believes the Engine stopped when it did not.
func TestEngineStopWithAgents(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and the console
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name, typed string
		outside     bool
		fails       bool
		code, stood int
		stops       int
		say         string
	}{
		{name: "typed", stood: 1, stops: 1, say: "the Engine is stopped"},
		{name: "outside its launcher", outside: true, code: ending.Code(ending.Refused), say: "acme's builder run outside their launcher"},
		{name: "a stand-down fails", fails: true, stood: 1, code: ending.Code(ending.Failed), say: "is still up"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t, parkRoster)
			p.worktree(t, "builder")
			if !c.outside {
				p.fake.Hold("acme", "builder")
			}
			p.session(t, map[string]string{"builder": "idle"})
			if c.outside {
				// a pid that lives on every system: nothing holds this session
				p.agentsJSON(t, fmt.Sprintf(`[{"sessionId":"11111111-1111-4111-8111-111111111110","pid":%d,"cwd":%q,"name":"builder","kind":"interactive","status":"idle","startedAt":1792500000000}]`,
					os.Getpid(), filepath.Join(p.home, "agents", "builder")))
			}
			// the Engine's lock is read there, and Windows tells a missing
			// folder from a missing file
			if err := os.MkdirAll(envDirs(t).State, 0o700); err != nil {
				t.Fatal(err)
			}
			door := stopDoor(spec.EngineFleet{Name: "acme", File: p.file})
			engineHere(t, door, &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseRunning}})
			stood := 0
			swap(t, &standDownFleet, func(StopOptions) int {
				stood++
				if c.fails {
					return ending.Code(ending.Failed)
				}
				p.fake = fakelauncher.New()
				p.agentsJSON(t, "[]")
				return 0
			})
			// ConfirmName asks again until the word is typed, for ever: one
			// question is all this person answers
			asked := 0
			person := &ask.Person{Reply: func(string) (string, bool) {
				if asked++; asked > 1 {
					panic("asked for the word twice")
				}
				return "stop", true
			}}
			atTerminal(t, person)
			dryRun(t, false)
			out, code := capture(t, func() int {
				return engineStop(t.Context(), envDirs(t), "", false, EngineStopOptions{WithAgents: true})
			})
			out += person.Said() // at a terminal the session prints to the person
			if code != c.code || stood != c.stood || len(door.sent) != c.stops || !strings.Contains(out, c.say) {
				t.Errorf("exit %d, %d stand-downs, %d stops; want %d, %d, %d, saying %q:\n%s", code, stood, len(door.sent), c.code, c.stood, c.stops, c.say, out)
			}
		})
	}
}

// A registered project whose file does not open refuses the stop, and an
// agent whose state is unread counts as one that may run.
//
// What it costs when this fails: the Engine goes while agents skein could
// not see are working.
func TestEngineStopCountsWhatItCannotRead(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and launchd
	for _, c := range []struct {
		o    plan.Observed
		want bool
	}{
		{o: plan.Observed{}, want: true},
		{o: plan.Observed{State: statecontract.Unknown}, want: true},
		{o: plan.Observed{State: statecontract.Unknown, Gone: true}},
		{o: plan.Observed{State: statecontract.Unknown, Gone: true, Held: true}, want: true},
		{o: plan.Observed{State: statecontract.Queued}},
		{o: plan.Observed{State: statecontract.Queued, Launching: true}, want: true},
		{o: plan.Observed{State: statecontract.Held}},
		{o: plan.Observed{State: statecontract.Held, Held: true, Dead: true}},
		{o: plan.Observed{State: statecontract.NotStarted}},
	} {
		if got := mayRun(c.o); got != c.want {
			t.Errorf("%+v may run: %v, want %v", c.o, got, c.want)
		}
	}
	p := newProject(t, parkRoster)
	d := envDirs(t)
	if _, err := registry.Register(d, "gone", filepath.Join(isolate.TempDir(t), "skein.toml"), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	door := stopDoor(spec.EngineFleet{Name: "acme", File: p.file})
	engineHere(t, door, &fakeEngineUnit{})
	out, code := capture(t, func() int { return engineStop(t.Context(), d, "", false, EngineStopOptions{}) })
	if code != ending.Code(ending.Refused) || len(door.sent) != 0 || !strings.Contains(out, "skein fleet remove gone") {
		t.Errorf("exit %d, %d stops:\n%s", code, len(door.sent), out)
	}
}

// agentsJSON is the fake claude's list, as written.
func (p *project) agentsJSON(t *testing.T, list string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), []byte(list), 0o600); err != nil {
		t.Fatal(err)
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
	// the lock is let go once the stop has said it waits, and not by the
	// clock: a slow runner reaches the wait after any time set here
	want := "waiting for acme's loop to end, which the Engine gives up to 30s"
	released := make(chan error, 1)
	out, code := captureThen(t, want, func() { released <- held.Release() },
		func() int { return engineStop(t.Context(), d, "", false, EngineStopOptions{}) })
	select {
	case err := <-released:
		if err != nil {
			t.Fatal(err)
		}
	default: // never said: the stop gave up on a lock still held
		if err := held.Release(); err != nil {
			t.Fatal(err)
		}
	}
	if code != 0 || !strings.Contains(out, want) || !strings.Contains(out, "the Engine is stopped until") {
		t.Errorf("exit %d, want 0 and %q:\n%s", code, want, out)
	}
}

// A fleet whose skein.toml can't be read, beside a good one, does not keep a
// person from stopping the Engine: with no agent of it running the Engine
// stops; with one, the refusal names the fleet, the agent, the check line and
// --with-agents, which stops the Engine leaving it open. It is counted
// whether the Engine keeps it or it is only registered.
//
// What it costs when this fails: one typing slip in one fleet's file leaves a
// person with no way to stop the Engine for any of them.
func TestEngineStopWithOneRosterThatCannotBeRead(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and the console
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name             string
		held, registered bool
		o                EngineStopOptions
		code, stops      int
		say              []string
	}{
		{name: "nothing runs", stops: 1, say: []string{"the Engine is stopped", "tidy: its agents are unread"}},
		{name: "nothing runs, registered only", registered: true, stops: 1, say: []string{"the Engine is stopped"}},
		{name: "an agent runs", held: true, code: ending.Code(ending.Refused), say: []string{
			"the Engine was not stopped: tidy's skein.toml can't be read, and agents run there: builder",
			"skein fleet check --fleet tidy", "skein engine stop --with-agents",
		}},
		{name: "an agent runs, --pause-first", held: true, o: EngineStopOptions{Park: true}, code: ending.Code(ending.Refused), say: []string{"skein fleet check --fleet tidy"}},
		{name: "an agent runs, --with-agents", held: true, o: EngineStopOptions{WithAgents: true, Yes: true}, stops: 1, say: []string{"tidy's agents open, every tool call of theirs refused", "the Engine is stopped"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t, parkRoster)
			d := envDirs(t)
			// the Engine's lock is read there
			if err := os.MkdirAll(d.State, 0o700); err != nil {
				t.Fatal(err)
			}
			bad := filepath.Join(isolate.TempDir(t), "skein.toml")
			if err := os.WriteFile(bad, []byte("skein = \"0.1\"\nfleet = \"tidy\"\nnot_a_key = 1\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if c.held {
				p.fake.Hold("tidy", "builder")
			}
			owned := []spec.EngineFleet{{Name: "acme", File: p.file}}
			if c.registered {
				if _, err := registry.Register(d, "tidy", bad, time.Unix(1, 0)); err != nil {
					t.Fatal(err)
				}
			} else {
				owned = append(owned, spec.EngineFleet{Name: "tidy", File: bad})
			}
			door := stopDoor(owned...)
			engineHere(t, door, &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseRunning}})
			swap(t, &standDownFleet, func(StopOptions) int {
				t.Error("a stand-down was asked for, and no agent of acme runs")
				return 0
			})
			dryRun(t, false)
			out, code := capture(t, func() int { return engineStop(t.Context(), d, "", false, c.o) })
			if code != c.code || len(door.sent) != c.stops {
				t.Errorf("exit %d, %d stops; want %d, %d:\n%s", code, len(door.sent), c.code, c.stops, out)
			}
			for _, want := range c.say {
				if !strings.Contains(out, want) {
					t.Errorf("the output lacks %q:\n%s", want, out)
				}
			}
		})
	}
}

// A stop whose Engine's end ran past its limit, or failed, says so in its last
// line, with what it ended without or failed on; any other says nothing of it.
//
// What it costs when this fails: a person who stopped the Engine is not told
// that a job or a database's close never returned, or failed.
func TestAStopSaysHowTheEnginesEndWentWrong(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineTraces
	for want, stop := range map[string]spec.EngineStop{
		"": {},
		"; its end was cut, as it still waited for the clock, and what was committed is read at its next start": {Cut: "the clock"},
		"; it failed as it stopped: no space left":                                                              {Error: "no space left"},
	} {
		swap(t, &EngineTraces, func(string) spec.EngineTraces { return engineLeft{stop: &stop} })
		if got := wentWrong("state"); got != want {
			t.Errorf("%+v: %q, want %q", stop, got, want)
		}
	}
}
