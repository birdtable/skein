package cmd

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// startSaid is what a start of hub, steward and e2e under hub says when the
// Engine answers with acts, one more each time, and closes on e with code.
func startSaid(t *testing.T, code int, e ui.Ending, warnings []string, acts ...spec.EngineAction) string {
	t.Helper()
	out, got := capture(t, func() int { return startPlays(t, played{size: 3}, code, e, warnings, acts...) })
	if got != code {
		t.Errorf("exit %d, want %d", got, code)
	}
	return out
}

// played is the fleet a start is played in: its size, and whether the Engine's
// row is said.
type played struct {
	size   int
	engine bool
}

// startPlays says that start in the fleet in, and gives its exit code.
func startPlays(t *testing.T, in played, code int, e ui.Ending, warnings []string, acts ...spec.EngineAction) int {
	t.Helper()
	was := ui.SwapOutcomes(nil)
	t.Cleanup(func() { ui.SwapOutcomes(was) })
	g := &growing{}
	for i := range acts {
		g.answers = append(g.answers, spec.EngineApplied{Actions: acts[:i+1]})
	}
	closes := spec.EngineAction{Action: closingMark + e.Word(), Outcome: spec.EngineActionDone, Reason: closingReason(e)}
	g.answers = append(g.answers, spec.EngineApplied{Code: code, Actions: append(slices.Clip(acts), closes)})
	fl := &crew{}
	fl.Roster = &roster.Formation{Project: "acme"}
	fl.Agents = []plan.Agent{{Name: "hub"}, {Name: "steward", Parent: "hub"}, {Name: "e2e", Parent: "hub"}}
	for i := len(fl.Agents); i < in.size; i++ {
		fl.Agents = append(fl.Agents, plan.Agent{Name: "b-" + strconv.Itoa(i), Parent: "hub"})
	}
	p := plan.Plan{Project: "acme", Warnings: warnings, Actions: []plan.Action{
		{Do: plan.Resume, Agent: "hub"}, {Do: plan.Start, Agent: "steward"}, {Do: plan.Wait, Agent: "e2e"},
	}}
	s := startingLines(fl, p)
	if in.engine {
		s.engine(t.Context())
	}
	d := sayingLanded(g, s)
	for {
		a, done, err := d.Applied(t.Context(), "c1", 0)
		if err != nil {
			t.Fatal(err)
		}
		if done {
			return s.endedAs(a)
		}
	}
}

// did is the worker's line for what came of name's start.
func did(verb, name, outcome, why string) spec.EngineAction {
	return spec.EngineAction{Action: verb + " " + name, Agent: name, Outcome: outcome, Reason: why}
}

// A fleet start says the fleet and its count before anything lands, a line an
// agent, and last the count alone; a start that failed says why, who waits on
// it and the line that tries it again, and exits 1.
//
// What it costs when this fails: a person reads a plan and not what came of
// it, or a fleet whose lead failed reads as started.
func TestAFleetStartSaysEachStartThenTheCount(t *testing.T) { //nolint:paralleltest // capture swaps the console
	queued := did("queued", "e2e", spec.EngineActionRefused, "hub is not up")
	steward := did("started", "steward", spec.EngineActionDone, "declared, not running")
	all := startSaid(t, 0, ui.Done("started 3; "+rosterRuns), nil,
		did("resumed", "hub", spec.EngineActionDone, "declared, not running"), steward, did("started", "e2e", spec.EngineActionDone, ""))
	golden(t, "screen-fleet-start.txt", all)
	if strings.Contains(all, rosterRuns) || strings.Contains(all, "the Engine applied it") {
		t.Errorf("it ends on more than its count:\n%s", all)
	}

	fell := startSaid(t, ending.Code(ending.Failed), applyFailed(1, 0, 0, []string{"hub"}), []string{"one", "two"},
		queued, did("failed", "hub", spec.EngineActionFailed, "start: skein waited 30 s for the Engine"), steward)
	golden(t, "screen-fleet-start-failed.txt", fell)
	if strings.Count(fell, "hub  ") != 1 || strings.Count(fell, "queued") != 1 {
		t.Errorf("a failure or a queue is said twice:\n%s", fell)
	}

	held := startSaid(t, 0, heldEnding(2, 1), []string{"one"},
		queued, did("started", "hub", spec.EngineActionDone, ""), steward)
	if !strings.HasSuffix(held, "\n\n2 started, 1 queued.  1 warning\n") || strings.Contains(held, "e2e") {
		t.Errorf("with one queued and none failed it says:\n%s", held)
	}
}

// An agent has one row in a fleet's start, its start's own: a step beside the
// start that failed, as arming its repo's hooks, is said under it, whichever
// came first, and holds nobody back. An agent with no row there, as one not
// paused to make room, is named. A folder not made is its start's failure,
// since nothing else says that the start did not go.
//
// What it costs when this fails: a person reads that an agent didn't start, and
// on the next line that it did, or never learns that its lead was not told.
func TestAFailedStepBesideAStartIsNotItsLine(t *testing.T) { //nolint:paralleltest // capture swaps the console
	failed := func(why string) spec.EngineAction { return did("failed", "hub", spec.EngineActionFailed, why) }
	started := did("started", "hub", spec.EngineActionDone, "declared, not running")
	waits := did("queued", "e2e", spec.EngineActionRefused, "hub is not up")
	for why, said := range map[string]string{
		"arm: no such file":                    "arming its repo's push hooks: no such file",
		"telling lead it started: no answer":   "telling lead it started: no answer",
		"keeping its session id s1: disk full": "keeping its session id s1: disk full",
	} {
		for order, acts := range map[string][]spec.EngineAction{"before": {failed(why), started, waits}, "after": {started, failed(why), waits}} {
			out := startSaid(t, 0, heldEnding(1, 1), nil, acts...)
			if !strings.Contains(out, "\n  hub       ✓ started\n              not done: "+said+"\n") || strings.Count(out, "hub  ") != 1 || strings.Contains(out, "didn't start") || strings.Contains(out, "e2e") {
				t.Errorf("%q %s a start that took says:\n%s", why, order, out)
			}
		}
	}
	steward := did("started", "steward", spec.EngineActionDone, "")
	for order, acts := range map[string][]spec.EngineAction{"first": {failed("park: it is busy"), steward}, "last": {steward, failed("park: it is busy")}} {
		if out := startSaid(t, 0, heldEnding(1, 0), nil, acts...); strings.Count(out, "\n  hub       · not done: pausing it to make room: it is busy\n") != 1 {
			t.Errorf("a pause that failed %s says:\n%s", order, out)
		}
	}
	for _, why := range []string{"worktree: the folder is there", "clone: no access", "include: disk full"} {
		if out := startSaid(t, ending.Code(ending.Failed), applyFailed(0, 0, 0, []string{"hub"}), nil, failed(why)); !strings.Contains(out, "didn't start: "+why+".") {
			t.Errorf("%q says:\n%s", why, out)
		}
	}
}
