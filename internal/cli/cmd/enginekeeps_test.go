package cmd

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// keptAcme is acme as the Engine's list of p's machine holds it, if it does.
func keptAcme(t *testing.T) (spec.Fleet, bool) {
	t.Helper()
	have, err := memoryList(envDirs(t).State).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(have, func(f spec.Fleet) bool { return f.Name == "acme" })
	if i < 0 {
		return spec.Fleet{}, false
	}
	return have[i], true
}

// acmeRoster is p's roster by the path the Engine keeps it by.
func acmeRoster(t *testing.T, p *project) string {
	t.Helper()
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatalf("open: exit %d", code)
	}
	return rosterPath(fl.Roster)
}

// A Command handed to the Engine for a fleet it does not keep leaves the
// fleet kept for rounds, with its roster, once the worker applied it: not
// before, so no round of a worker just started plans beside the Command.
//
// What it costs when this fails: a fleet's agents run with the Engine
// keeping it on call alone, and nothing wakes, stands down or starts them
// again.
func TestACommandLeavesItsFleetKeptForRounds(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	keptFirst := true
	p, door := engined(t, func() { _, keptFirst = keptAcme(t) })
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || len(door.sent) != 1 || len(p.starts()) != 1 {
		t.Fatalf("up: exit %d, %d sent, starts %v\n%s", code, len(door.sent), p.starts(), out)
	}
	if keptFirst {
		t.Error("the fleet was kept before its Command was applied")
	}
	f, ok := keptAcme(t)
	if !ok || f.File != door.sent[0].File {
		t.Fatalf("kept %+v (%v), want acme with %s", f, ok, door.sent[0].File)
	}
	says(t, "up", out, "acme to the Engine  once this is applied", "the roster runs")
}

// A fleet the Engine keeps already is not handed again, whatever the
// caller's environment: its worker keeps the one it runs with.
//
// What it costs when this fails: each caller on another config home hands
// the fleet anew, and its worker ends and starts again for each.
func TestAKeptFleetIsNotHandedAgain(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	p, door := engined(t, nil)
	was := spec.Fleet{Name: "acme", File: acmeRoster(t, p), Env: map[string]string{spec.ConfigDirVar: "/elsewhere"}}
	if _, err := memoryList(envDirs(t).State).Hand(context.Background(), was); err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || len(door.sent) != 1 {
		t.Fatalf("up: exit %d, %d sent\n%s", code, len(door.sent), out)
	}
	if f, _ := keptAcme(t); !f.Same(was) {
		t.Errorf("kept %+v, want it left as %+v", f, was)
	}
	if strings.Contains(out, "acme to the Engine  once") {
		t.Errorf("up handed a kept fleet again:\n%s", out)
	}
}

// A fleet the Engine keeps with another roster is refused before anything
// is handed or started, naming that roster.
//
// What it costs when this fails: a command starts agents of a fleet whose
// rounds another roster makes.
func TestAFleetKeptWithAnotherRosterStartsNothing(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	p, door := engined(t, nil)
	other := spec.Fleet{Name: "acme", File: "/elsewhere/skein.toml"}
	if _, err := memoryList(envDirs(t).State).Hand(context.Background(), other); err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code == 0 || len(door.sent) != 0 || len(p.starts()) != 0 {
		t.Fatalf("up: exit %d, %d sent, starts %v, want refused with none\n%s", code, len(door.sent), p.starts(), out)
	}
	says(t, "up", out, "keeps acme with the roster /elsewhere/skein.toml")
	if f, _ := keptAcme(t); !f.Same(other) {
		t.Errorf("kept %+v, want it left as %+v", f, other)
	}
}

// twoRoster is acme with two builders, each to start.
const twoRoster = parkRoster + `
[[agent]]
name     = "builder-2"
role     = "builder"
repo     = "me/acme"
worktree = "builder-2"
`

// enginedTwo is engined for twoRoster.
func enginedTwo(t *testing.T) (*project, *fakeDoor) {
	t.Helper()
	p := newProject(t, twoRoster)
	p.worktree(t, "builder")
	p.worktree(t, "builder-2")
	dryRun(t, false)
	door := &fakeDoor{upAt: 1}
	done := map[string]spec.EngineApplied{}
	door.applied = func(c spec.EngineCommand) (spec.EngineApplied, bool) {
		if a, ok := done[c.ID]; ok {
			return a, true
		}
		done[c.ID] = doCommand(context.Background(), p.file, c)
		return done[c.ID], true
	}
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
	return p, door
}

// startsIn is the agents p's round would start afresh.
func startsIn(t *testing.T, p *project) []string {
	t.Helper()
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatalf("open: exit %d", code)
	}
	r, code := roundPlan(context.Background(), fl)
	if code != 0 {
		t.Fatalf("round's plan: exit %d", code)
	}
	var out []string
	for _, a := range r.Actions {
		if a.Do == plan.Start {
			out = append(out, a.Agent)
		}
	}
	return out
}

// A start of one agent on a fleet the Engine does not keep keeps it, and
// starts that agent alone; the fleet's next round starts no other, which a
// round of a fleet up keeps would.
//
// What it costs when this fails: a start of one agent brings up the whole
// roster, or the fleet runs with no rounds.
func TestAStartKeepsItsFleetAndStartsTheAgentItNames(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, con.DryRun() and what the worker's fleet is kept for
	p, door := enginedTwo(t)
	out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
	if code != 0 || len(door.sent) != 1 || !slices.Equal(p.starts(), []string{"builder"}) {
		t.Fatalf("start: exit %d, %d sent, starts %v\n%s", code, len(door.sent), p.starts(), out)
	}
	if f, ok := keptAcme(t); !ok || f.Env[roundsVar] != roundsNamed {
		t.Fatalf("kept %+v (%v), want acme kept for a command", f, ok)
	}
	says(t, "start", out, "starts no other agent until")
	if got := startsIn(t, p); !slices.Equal(got, []string{"builder-2"}) {
		t.Fatalf("a round of a fleet up keeps starts %v, want builder-2", got)
	}
	swap(t, &keptFor, func() string { return roundsNamed })
	if got := startsIn(t, p); len(got) != 0 {
		t.Errorf("a round of a fleet kept for a start starts %v, want none", got)
	}
}

// An up on a fleet the Engine keeps for another command keeps it for up's
// rounds, which start the rest of the roster.
//
// What it costs when this fails: after an up, the roster's other agents
// never start, though the person asked for the roster.
func TestAnUpKeepsAFleetForTheRoundsThatStartTheRoster(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	p, _ := enginedTwo(t)
	if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) }); code != 0 {
		t.Fatalf("start: exit %d\n%s", code, out)
	}
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 {
		t.Fatalf("up: exit %d\n%s", code, out)
	}
	if f, ok := keptAcme(t); !ok || f.Env[roundsVar] != "" {
		t.Errorf("kept %+v (%v), want acme kept for up's rounds", f, ok)
	}
	says(t, "up", out, "starting each declared agent as room frees")
}
