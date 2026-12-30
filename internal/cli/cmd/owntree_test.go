package cmd

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/fixtures"
)

// ownTreeOf is the note a fleet's start or stop, verb, by who ends its plan on.
func ownTreeOf(who, verb string) string {
	return "only " + who + " and the agents under it: an agent's fleet " + verb + " acts on its own tree"
}

// asAgent has the commands after it run in who's session, "" for a person's.
func asAgent(t *testing.T, who string) {
	t.Helper()
	project := ""
	if who != "" {
		project = "acme"
	}
	t.Setenv("SKEIN_AGENT", who)
	t.Setenv("SKEIN_FLEET", project)
}

// An agent's fleet start plans itself and the agents under it, and says so,
// in the plan as a person reads it and as --json has it; a top agent's and a
// person's plan every agent and say nothing of a tree.
//
// What it costs when this fails: a lead's dry run shows another team's agents
// as about to start, and the lead reports a plan the start then does not make.
func TestAnAgentsFleetStartPlansItsOwnTree(t *testing.T) { //nolint:paralleltest // serial: it sets SKEIN_AGENT and con.DryRun()
	p := newProject(t, twoTeams)
	dryRun(t, true)
	all := []string{"a1", "b1", "hub", "lead-a", "lead-b"}
	for _, c := range []struct {
		who  string
		want []string
	}{
		{"", all}, {"hub", all}, {"lead-a", []string{"a1", "lead-a"}}, {"b1", []string{"b1"}},
	} {
		asAgent(t, c.who)
		note := ownTreeOf(c.who, "start")
		kept := len(c.want) < len(all)
		for name, start := range map[string]func(PlanOptions) int{
			"plan": func(o PlanOptions) int { return Plan(envDirs(t), o) },
			"up":   func(o PlanOptions) int { return Up(envDirs(t), o) },
		} {
			swapDetail(t)
			out, code := capture(t, func() int { return start(PlanOptions{File: p.file}) })
			var got plan.Plan // as --json's detail has it
			if d := ui.Detailed.Load(); d != nil {
				got, _ = d.Plan.(plan.Plan)
			}
			var agents []string
			for _, a := range got.Actions {
				if a.Agent != "" {
					agents = append(agents, a.Agent)
				}
			}
			slices.Sort(agents)
			if agents = slices.Compact(agents); !slices.Equal(agents, c.want) || slices.Contains(got.Notes, note) != kept {
				t.Errorf("%q's %s plans %v with the notes %q, want %v", c.who, name, agents, got.Notes, c.want)
			}
			if code != 0 || strings.Contains(out, note) != kept || strings.Contains(out, " a1  ") != slices.Contains(c.want, "a1") {
				t.Errorf("%q's %s: exit %d, want the tree said: %t\n%s", c.who, name, code, kept, out)
			}
		}
	}
	if s := p.starts(); len(s) != 0 {
		t.Errorf("a dry run started %v", s)
	}
}

// The agents outside an agent's tree take no room in its fleet start's plan:
// with one place left under the cap, b1 has it though a1, of the other team,
// comes before it in the roster. A person's start gives the place to a1.
//
// What it costs when this fails: a lead brings its team up, is told its
// builder waits behind another team's agent that nobody is starting, and
// nothing starts at all.
func TestAnAgentsFleetStartCountsRoomForItsOwnTree(t *testing.T) { //nolint:paralleltest // serial: it sets SKEIN_AGENT and con.DryRun()
	p := newProject(t, strings.Replace(twoTeams, "cap = 6", "cap = 4", 1))
	up := map[string]string{"hub": "idle", "lead-a": "idle", "lead-b": "idle"}
	for a := range up {
		p.worktree(t, a)
		p.fake.Hold("acme", a)
	}
	p.session(t, up)
	dryRun(t, true)
	for _, c := range []struct{ who, starts, queued string }{{"lead-b", "b1", ""}, {"", "a1", "b1"}} {
		asAgent(t, c.who)
		swapDetail(t)
		out, code := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
		got, _ := ui.Detailed.Load().Plan.(plan.Plan)
		var starts, queued []string
		for _, a := range got.Actions {
			switch {
			case a.Starts():
				starts = append(starts, a.Agent)
			case a.Do == plan.Queued:
				queued = append(queued, a.Agent)
			}
		}
		if s, q := strings.Join(starts, " "), strings.Join(queued, " "); s != c.starts || q != c.queued {
			t.Errorf("%q's fleet start: exit %d, starts %q and queues %q, want %q and %q\n%s", c.who, code, s, q, c.starts, c.queued, out)
		}
	}
}

// swapDetail clears the run's --json detail, and puts it back after the test.
func swapDetail(t *testing.T) {
	t.Helper()
	was := ui.Detailed.Load()
	t.Cleanup(func() { ui.Detailed.Store(was) })
	ui.Detailed.Store(nil)
}

// An agent's fleet start that has the Engine own the fleet leaves off every
// agent outside its tree that is down, since the Engine's rounds start each
// one declared, and its dry run names them. A top agent's leaves off none.
//
// What it costs when this fails: a lead brings its team up, and a minute later
// the Engine has started every other team, which nobody asked for.
func TestAnAgentsFleetStartLeavesTheOtherTeamsOff(t *testing.T) { //nolint:paralleltest // serial: it sets SKEIN_AGENT, and swaps EngineDoor and con.DryRun()
	for _, c := range []struct {
		who string
		off []string
	}{{"lead-a", []string{"b1", "hub", "lead-b"}}, {"hub", nil}} {
		_, _ = ownedHere(t)
		p := newProject(t, twoTeams)
		held := func() []string {
			t.Helper()
			h, err := holdsOf(envDirs(t), "acme").ReadStoppedIn(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			return slices.Sorted(maps.Keys(h))
		}
		asAgent(t, c.who)
		said := "only " + c.who + " and the agents under it were asked for; left off: hub, lead-b, b1"
		dryRun(t, true)
		for name, start := range map[string]func(PlanOptions) int{
			"plan": func(o PlanOptions) int { return Plan(envDirs(t), o) },
			"up":   func(o PlanOptions) int { return Up(envDirs(t), o) },
		} {
			out, code := capture(t, func() int { return start(PlanOptions{File: p.file}) })
			if code != 0 || strings.Contains(out, said) != (c.off != nil) || len(held()) != 0 || len(handed(t)) != 0 {
				t.Errorf("%s's %s, dry: exit %d, held %v, owned %v\n%s", c.who, name, code, held(), handed(t), out)
			}
		}
		con.SetDryRun(false)
		out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
		if !slices.Equal(held(), c.off) || len(handed(t)) != 1 {
			t.Errorf("%s's fleet start: exit %d, held %v, want %v; owned %v\n%s", c.who, code, held(), c.off, handed(t), out)
		}
	}
}

// An agent's fleet start starts who is down in its own tree and lifts the
// stops of its own tree alone, by itself and through the Engine's loop, which works the tree
// out from the Command's caller.
//
// What it costs when this fails: a lead that brings its team up starts the
// agents a person stopped on another team.
func TestAnAgentsFleetStartStartsAndLiftsItsOwnTree(t *testing.T) { //nolint:paralleltest // serial: it sets SKEIN_AGENT, EngineDoor and con.DryRun()
	for _, engine := range []bool{false, true} {
		p := newProject(t, twoTeams)
		for _, a := range []string{"hub", "lead-a", "lead-b", "a1", "b1"} {
			p.worktree(t, a)
		}
		// a start waits for its parent: with hub up, lead-b could start too
		p.fake.Hold("acme", "hub")
		p.fake.Hold("acme", "lead-a")
		p.session(t, map[string]string{"hub": "idle", "lead-a": "idle"})
		dryRun(t, false)
		if out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Names: []string{"a1", "b1"}}) }); code != 0 {
			t.Fatalf("the person's stop: exit %d\n%s", code, out)
		}
		asAgent(t, "lead-a")
		door := &fakeDoor{upAt: 1, applied: func(c spec.EngineCommand) (spec.EngineApplied, bool) {
			t.Setenv("SKEIN_AGENT", "") // the loop's process is no agent's: the Command names the caller
			defer t.Setenv("SKEIN_AGENT", "lead-a")
			return doCommand(context.Background(), p.file, c), true
		}}
		if engine {
			swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
		}
		out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
		started := p.starts()
		if code != 0 || len(started) != 1 || !strings.Contains(started[0], "a1") || !strings.Contains(out, ownTreeOf("lead-a", "start")) {
			t.Errorf("engine %t: exit %d, started %v, want a1 alone\n%s", engine, code, started, out)
		}
		if engine && !slices.ContainsFunc(door.sent, func(c spec.EngineCommand) bool { return c.Command == names.VerbUp && c.Caller == "lead-a" }) {
			t.Errorf("no fleet start of lead-a's was handed on: %+v", door.sent)
		}
		// lead-b is down and outside the tree, so a start the Engine then owns the fleet for leaves it off
		want := []string{"b1"}
		if engine {
			want = []string{"b1", "lead-b"}
		}
		held, err := holdsOf(envDirs(t), "acme").Liftable(nil)
		if err != nil || !slices.Equal(held, want) {
			t.Errorf("engine %t: still held %v (%v), want %v", engine, held, err, want)
		}
	}
}

// An agent's fleet stop asks the agents under it, says so and leaves the
// rest as they are; one with nobody under it stops nobody, and a top agent's
// asks everyone but itself.
//
// What it costs when this fails: a lead putting its team away for the night
// stands down every other team too, mid ticket.
func TestAnAgentsFleetStopAsksItsOwnTree(t *testing.T) {
	p := newProject(t, twoTeams)
	idle := map[string]string{}
	for _, a := range []string{"hub", "lead-a", "lead-b", "a1", "b1"} {
		p.worktree(t, a)
		p.fake.Hold("acme", a)
		idle[a] = "idle"
	}
	p.session(t, idle)
	dryRun(t, true)
	for _, c := range []struct{ who, hold string }{
		{"lead-a", "a1 would stay stopped"}, {"a1", ""}, {"hub", "a1, b1, lead-a, lead-b would stay stopped"},
	} {
		asAgent(t, c.who)
		out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, All: true}) })
		if code != 0 || !strings.Contains(out, "left out: "+c.who) || strings.Contains(out, ownTreeOf(c.who, "stop")) != (c.who != "hub") {
			t.Errorf("%s's fleet stop: exit %d\n%s", c.who, code, out)
		}
		if hold := strings.Contains(out, "would stay stopped"); hold != (c.hold != "") || !strings.Contains(out, c.hold) || c.who != "hub" && strings.Contains(out, "b1") {
			t.Errorf("%s's fleet stop holds others than %q:\n%s", c.who, c.hold, out)
		}
	}
	t.Setenv("SKEIN_AGENT", "lead-a")
	t.Setenv("SKEIN_FLEET", "shop")
	if out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, All: true}) }); code != ending.Code(ending.Refused) || !strings.Contains(out, "lead-a is shop's agent, not acme's") {
		t.Errorf("another fleet's agent: exit %d\n%s", code, out)
	}
	// its launch names tidy's roster, and it types SKEIN_FLEET=acme
	theirs := filepath.Join(fixtures.Project("tidy"), "skein.toml")
	t.Setenv("SKEIN_ROSTER", theirs)
	t.Setenv("SKEIN_FLEET", "acme")
	if out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, All: true}) }); code != ending.Code(ending.Refused) || !strings.Contains(out, "lead-a is tidy's agent, not acme's") {
		t.Errorf("another fleet's agent that names this one: exit %d\n%s", code, out)
	}
	t.Setenv("SKEIN_ROSTER", theirs+".gone")
	if out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, All: true}) }); code != ending.Code(ending.Refused) || !strings.Contains(out, "skein can't tell whose agent lead-a is") {
		t.Errorf("an agent whose roster is unread: exit %d\n%s", code, out)
	}
}
