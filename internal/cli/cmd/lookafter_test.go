package cmd

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// doneDoor is an Engine that is up and whose worker does every Command.
func doneDoor() *fakeDoor {
	return &fakeDoor{upAt: 1, applied: func(spec.EngineCommand) (spec.EngineApplied, bool) { return spec.EngineApplied{}, true }}
}

// ownedHere is a project with the Engine up, its list the test's, and
// nothing done yet.
func ownedHere(t *testing.T) (*project, *fakeDoor) {
	t.Helper()
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	door := doneDoor()
	engineHere(t, door, &fakeEngineUnit{})
	swap(t, &loginServiceHere, false)
	runsAs(t, aBinary(t))
	return p, door
}

// A fleet's start has the Engine own the fleet, and says in one line whether
// the Engine starts at login; its dry run says the line and owns nothing. A
// person's start from a shell with other settings owns it again with them,
// and an agent's leaves the settings as they were.
//
// What it costs when this fails: a fleet a person started stays down once an
// agent falls, or an agent's shell changes what every other agent runs with.
func TestAFleetStartHasTheEngineOwnTheFleet(t *testing.T) {
	p, _ := ownedHere(t)
	up := func() string {
		t.Helper()
		out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
		if code != 0 {
			t.Fatalf("fleet start: exit %d\n%s", code, out)
		}
		return out
	}
	dryRun(t, true)
	if out := up(); strings.Count(strings.ToLower(out), "start at login: off") != 1 || len(handed(t)) != 0 {
		t.Fatalf("the dry run: listed %v\n%s", handed(t), out)
	}
	con.SetDryRun(false)
	out := up()
	if got := handed(t); len(got) != 1 || got[0].Name != "acme" || got[0].File != realOf(t, p.file) || strings.Count(strings.ToLower(out), "start at login: off") != 1 {
		t.Fatalf("listed %v\n%s", got, out)
	}
	for _, word := range []string{"keep", "kept"} {
		if strings.Contains(out, word) {
			t.Errorf("fleet start says %q:\n%s", word, out)
		}
	}
	was := handed(t)[0]
	t.Setenv("PATH", isolate.TempDir(t))
	t.Setenv("SKEIN_AGENT", "hub")
	if up(); !handed(t)[0].Same(was) {
		t.Errorf("an agent's start changed the fleet's settings: %v, was %v", handed(t)[0].Env, was.Env)
	}
	t.Setenv("SKEIN_AGENT", "")
	if up(); handed(t)[0].Same(was) {
		t.Error("a person's start from another shell left the fleet's old settings")
	}
}

// The Engine's worker of a fleet runs without what the shell that started the
// fleet has unset, though the Engine's own process has it set.
//
// What it costs when this fails: a person whose Engine was started in a shell
// with another runtime home has every start refused, as from another home.
func TestAFleetsWorkerLacksWhatItsStarterHasUnset(t *testing.T) {
	homeVar := spec.Wired.Runtime("").Env.EnvSettings()[1]
	p, _ := ownedHere(t)
	dryRun(t, false)
	t.Setenv(homeVar, "")
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || len(handed(t)) != 1 {
		t.Fatalf("fleet start: exit %d, listed %v\n%s", code, handed(t), out)
	}
	env := engine.WorkerEnv([]string{homeVar + "=/the/engine's", "PATH=/bin"}, handed(t)[0], "SKEIN_ENGINE_FLEET")
	if slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, homeVar+"=") }) {
		t.Errorf("the worker has the Engine's own %s: %v", homeVar, env)
	}
}

// The start of one agent has the Engine own the fleet too, and leaves off the
// agents nobody asked for: held, with status's reason, before the Engine has
// the fleet. A fleet the Engine owns already is left as it is. The whole
// fleet's start lifts those holds.
//
// What it costs when this fails: a person starts one agent and the Engine
// starts all of them, or an agent left off can't be started with the rest.
func TestAnAgentsStartLeavesTheOthersOff(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and con.DryRun()
	p, door := ownedHere(t)
	start := func() string {
		t.Helper()
		out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "hub"}) })
		if code != 0 && !con.DryRun() {
			t.Fatalf("agent start: exit %d\n%s", code, out)
		}
		return out
	}
	held := func() map[string]plan.Stop {
		t.Helper()
		h, err := holdsOf(envDirs(t), "acme").ReadStoppedIn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	dryRun(t, true)
	if out := start(); !strings.Contains(out, "only hub was asked for; left off: builder") || len(held()) != 0 || len(handed(t)) != 0 {
		t.Fatalf("the dry run: held %v, listed %v\n%s", held(), handed(t), out)
	}
	con.SetDryRun(false)
	out := start()
	if h := held(); len(h) != 1 || h["builder"].For != plan.NotAsked || len(handed(t)) != 1 {
		t.Fatalf("held %v, listed %v\n%s", h, handed(t), out)
	}
	if note := plan.HoldNote(held()["builder"], ""); !strings.Contains(note, "nobody asked for this one") {
		t.Errorf("status's reason: %q", note)
	}
	sent := len(door.sent)
	out, _ = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if !slices.ContainsFunc(door.sent[sent:], func(c spec.EngineCommand) bool { return c.Command == lifeLift && c.Args[argAgents] == "" }) {
		t.Errorf("fleet start asked for no lift of every hold: sent %+v\n%s", door.sent[sent:], out)
	}
	// the fake Engine's worker does nothing with it, so what it does is done here
	if lifted, err := holdsOf(envDirs(t), "acme").ReleaseStopped(t.Context(), nil); err != nil || !slices.Equal(lifted, []string{"builder"}) {
		t.Errorf("the fleet's lift released %v, %v, want builder", lifted, err)
	}
	if out := start(); len(held()) != 0 || strings.Contains(out, "left off") {
		t.Errorf("a start in a fleet the Engine owns held %v:\n%s", held(), out)
	}
}

// The start of an agent that runs already has the Engine own the fleet as any
// start does, and tells --json that the agent is started.
//
// What it costs when this fails: a person starts an agent that runs in a fleet
// the Engine does not own, is told it runs, and it stays down once it falls;
// and a script that asked for JSON reads of no agent.
func TestAStartOfAnAgentThatRunsHasTheEngineOwnTheFleet(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and con.DryRun()
	p, _ := ownedHere(t)
	p.worktree(t, "hub")
	p.fake.Hold("acme", "hub")
	p.session(t, map[string]string{"hub": "idle"})
	dryRun(t, false)
	was := ui.SwapOutcomes(nil)
	t.Cleanup(func() { ui.SwapOutcomes(was) })
	out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "hub"}) })
	if code != 0 || !strings.Contains(out, "hub   already running, idle.") || len(p.starts()) != 0 {
		t.Fatalf("start hub, which runs: exit %d, started %v\n%s", code, p.starts(), out)
	}
	if got := handed(t); len(got) != 1 || got[0].Name != "acme" {
		t.Errorf("the Engine owns %v, want acme\n%s", got, out)
	}
	if told := ui.Outcomes(); !slices.Contains(told, ui.Outcome{Name: "hub", Result: ui.ResultStarted}) {
		t.Errorf("--json is told %+v, want hub started", told)
	}
}

// An agent is meant to run where it runs, may run, waits for its start, fell
// or is declared to run and nothing holds it. One stopped, paused, asleep or
// started on demand alone is not, and one this command just put down is not,
// though its launcher lists it a moment longer.
//
// What it costs when this fails: the Engine lets a fleet go with an agent
// queued in it, or goes on with one that is all stopped.
func TestWhoIsMeantToRun(t *testing.T) {
	t.Parallel()
	runs := plan.Observed{Held: true, State: contract.Idle}
	down := plan.Observed{State: contract.NotStarted}
	for _, c := range []struct {
		name  string
		a     plan.Agent
		o     plan.Observed
		since time.Time
		put   []string
		want  bool
	}{
		{name: "runs", o: runs, want: true},
		{name: "runs, stopped before", a: plan.Agent{Stopped: "stop"}, o: runs, want: true},
		{name: "runs, just put down", a: plan.Agent{Stopped: "stop"}, o: runs, put: []string{"builder"}},
		{name: "unread", a: plan.Agent{Stopped: "stop"}, o: plan.Observed{State: contract.Unknown}, want: true},
		{name: "declared, down", o: down, want: true},
		{name: "stopped", a: plan.Agent{Stopped: "stop"}, o: down},
		{name: "paused", a: plan.Agent{Parked: true, OnDemand: true}, o: down},
		{name: "paused, a note waits", a: plan.Agent{Parked: true, OnDemand: true, Held: 1}, o: down, want: true},
		{name: "on demand, queued", a: plan.Agent{OnDemand: true}, o: down, since: time.Unix(1, 0), want: true},
		{name: "parked to link again", a: plan.Agent{Parked: true, OnDemand: true, Relinking: true}, o: down, want: true},
		{name: "a run that ended", a: plan.Agent{Instance: true}, o: down},
		{name: "adopted, down", a: plan.Agent{Adopted: true}, o: down},
	} {
		c.a.Name = "builder"
		fl := &crew{}
		fl.Agents = []plan.Agent{c.a}
		fl.World.Observed = map[string]plan.Observed{"builder": c.o}
		fl.World.Since = map[string]time.Time{}
		if !c.since.IsZero() {
			fl.World.Since["builder"] = c.since
		}
		if got := fl.meantToRun(c.put); got != c.want {
			t.Errorf("%s: meant to run %t, want %t", c.name, got, c.want)
		}
	}
}

// A stop has the Engine let the fleet go only where it leaves no agent meant
// to run: one agent's stop with another declared to run leaves the fleet, the
// last one's lets it go, and a dry run says so and sends nothing. A fleet the
// Engine does not own is not let go.
//
// What it costs when this fails: stopping one agent ends the restarts of all
// the others, or a stopped fleet's rounds go on.
func TestTheLastAgentsStopLetsTheFleetGo(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and con.DryRun()
	p, door := ownedHere(t)
	door.owned = []spec.EngineFleet{{Name: "acme", File: p.file}}
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	hold := func(who ...string) {
		t.Helper()
		if err := holdsOf(envDirs(t), "acme").HoldStopped(t.Context(), who, "stop", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	settle := func(down ...string) string {
		t.Helper()
		fl.read(t.Context())
		out, _ := capture(t, func() int { fl.letGo(t.Context(), down); return 0 })
		return out
	}
	dryRun(t, false)
	hold("builder")
	if out := settle("builder"); len(door.letGo) != 0 {
		t.Fatalf("builder's stop let the fleet go with hub meant to run:\n%s", out)
	}
	hold("hub")
	con.SetDryRun(true)
	if out := settle("hub"); !strings.Contains(strings.Join(strings.Fields(out), " "), "would end the Engine's rounds of acme") || len(door.letGo) != 0 {
		t.Errorf("the dry run sent %v:\n%s", door.letGo, out)
	}
	con.SetDryRun(false)
	if out := settle("hub"); !slices.Equal(door.letGo, []string{"acme"}) {
		t.Errorf("the last stop sent %v, want acme:\n%s", door.letGo, out)
	}
	door.owned = nil
	if settle("hub"); len(door.letGo) != 1 {
		t.Errorf("a fleet the Engine does not own was let go: %v", door.letGo)
	}
}

// A fleet's stop that leaves an agent up over unsaved work ends refused with
// the reason unsaved_work, says "unsaved work" in words that name no git and
// no push, and prints what the stop check answered as it came.
//
// What it costs when this fails: a script reads the refusal as another one,
// or a person whose stop hook checks something else is told about git.
func TestAStopThatLeavesUnsavedWorkSaysSo(t *testing.T) { //nolint:paralleltest // serial: it takes the process's streams
	tally := &fleetTally{refused: []string{"builder: the sheet has 3 open cells"}, unsaved: true, code: ending.Code(ending.Refused)}
	out, code := capture(t, func() int { return tally.endRefused("1 stood down clean, 1 refused", "skein fleet stop --apply") })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "builder: the sheet has 3 open cells") || !strings.Contains(out, "unsaved work") ||
		strings.Contains(out, "git") || strings.Contains(out, "push") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

// A fleet's start the Engine took and has not said is done has it own the
// fleet all the same, since its worker goes on with it; one the Engine took
// none of, where the line says to run it again, does not.
//
// What it costs when this fails: a start on a loaded machine leaves agents
// that nothing starts again, or a refused start goes on by itself.
func TestAStartTheEngineIsStillAtOwnsTheFleet(t *testing.T) { //nolint:paralleltest // serial: it reads the run's last ending
	for _, c := range []struct {
		name string
		end  ui.Ending
		want bool
	}{
		{"not said to be done", ui.Refused("the Engine took this and has not said it is done"), false},
		{"queued", ui.Refused("queued").Because(reasons.CauseQueued), false},
		{"the fleet moved", ui.Refused("run it again").Because(reasons.CauseFleetMoved), true},
		{"the Engine is slow", ui.Refused("no answer").Because(reasons.CauseEngineSlow), true},
	} {
		capture(t, func() int { return ui.End(c.end) })
		if got := untaken(ending.Code(ending.NotReady)); got != c.want {
			t.Errorf("%s: nothing taken %t, want %t", c.name, got, c.want)
		}
	}
}
