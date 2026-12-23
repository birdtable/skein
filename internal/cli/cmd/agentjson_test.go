package cmd

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// What an apply, the Engine's worker and a fleet stop did is told agent by
// agent, each a result of the closed set: a start that failed is
// not_started with start_failed, a queue queued, a park parked, a close
// stopped, and a close R3 refused not_stopped over unsaved work, which a stop
// left for any other cause does not say. An action of no one agent, and a
// leave, tell nothing. An agent has one result, its last, and one that fell
// short always has a reason.
//
// What it costs when this fails: a --json run's agents say what the text
// form does not, a script finds a result word no one wrote it for, reads an
// agent twice, or is told to save work that is saved.
func TestEachAgentsResultIsTold(t *testing.T) { //nolint:paralleltest // ui.Outcomes is the run's
	was := ui.SwapOutcomes(nil)
	t.Cleanup(func() { ui.SwapOutcomes(was) })
	p := plan.Plan{Actions: []plan.Action{
		{Do: plan.Start, Agent: "hub"}, {Do: plan.Resume, Agent: "lead"}, {Do: plan.Start, Agent: "builder-2"},
		{Do: plan.Queued, Agent: "builder-3"}, {Do: plan.Park, Agent: "steward"}, {Do: plan.Leave, Agent: "e2e"},
	}}
	toldApply(p, []plan.Result{{Agent: "hub"}, {Agent: "lead"}, {Agent: "builder-2", Err: "no pane"}, {Agent: "steward"}})
	toldActions([]spec.EngineAction{
		{Action: "started box-1", Agent: "box-1", Outcome: spec.EngineActionDone},
		{Action: "queued box-2", Agent: "box-2", Outcome: spec.EngineActionRefused},
		{Action: "refused box-3", Agent: "box-3", Outcome: spec.EngineActionRefused},
		{Action: "refused stop box-4", Agent: "box-4", Outcome: spec.EngineActionRefused},
		{Action: "worktree box-5", Agent: "box-5", Outcome: spec.EngineActionDone},
		{Action: "cloned acme", Outcome: spec.EngineActionDone},
	})
	toldActions([]spec.EngineAction{
		{Action: "closed box-6", Agent: "box-6", Outcome: spec.EngineActionDone},
		{Action: "started box-6", Agent: "box-6", Outcome: spec.EngineActionDone},
	})
	var tally fleetTally
	tally.add("one", stopOutcome{Closed: true})
	tally.add("two", stopOutcome{Code: ending.Code(ending.Refused), Unsaved: true})
	tally.add("three", stopOutcome{Code: ending.Code(ending.Refused), Why: "now runs another session"})
	tally.add("four", stopOutcome{Code: ending.Code(ending.NotReady)})
	tally.refuse("five", "runs outside skein")
	tally.isDown("six")
	want := []ui.Outcome{
		{Name: "hub", Result: ui.ResultStarted},
		{Name: "lead", Result: ui.ResultResumed},
		{Name: "builder-2", Result: ui.ResultNotStarted, Reason: reasons.CauseStartFailed},
		{Name: "builder-3", Result: ui.ResultQueued, Reason: reasons.CauseQueued},
		{Name: "steward", Result: ui.ResultParked},
		{Name: "box-1", Result: ui.ResultStarted},
		{Name: "box-2", Result: ui.ResultQueued, Reason: reasons.CauseQueued},
		{Name: "box-3", Result: ui.ResultRefused, Reason: reasons.CauseRefused},
		{Name: "box-4", Result: ui.ResultNotStopped, Reason: reasons.CauseUnsavedWork},
		{Name: "box-6", Result: ui.ResultStarted},
		{Name: "one", Result: ui.ResultStopped},
		{Name: "two", Result: ui.ResultNotStopped, Reason: reasons.CauseUnsavedWork},
		{Name: "three", Result: ui.ResultNotStopped, Reason: reasons.CauseRefused},
		{Name: "four", Result: ui.ResultNotStopped, Reason: reasons.CauseNotReady},
		{Name: "five", Result: ui.ResultNotStopped, Reason: reasons.CauseRefused},
		{Name: "six", Result: ui.ResultStopped},
	}
	if !slices.Equal(ui.Outcomes(), want) {
		t.Errorf("told\n%+v\nwant\n%+v", ui.Outcomes(), want)
	}
	for _, o := range ui.Outcomes() {
		if !slices.Contains(ui.Results(), o.Result) {
			t.Errorf("%s's result %q is off the closed set", o.Name, o.Result)
		}
		if ui.Fell(o.Result) != (o.Reason != "") {
			t.Errorf("%s is %s with the reason %q: one that fell short has a reason, and no other", o.Name, o.Result, o.Reason)
		}
	}
}

// A start's dry run tells each agent by what it would come to: planned
// where it would start or park it, queued, held or refused with why where it
// would not, and nothing of one it leaves alone. The plan is kept for the
// answer.
//
// What it costs when this fails: a script reads that a dry run started an
// agent, or finds no reason for one that would wait.
func TestADryRunTellsWhatItWouldDo(t *testing.T) { //nolint:paralleltest // ui.Outcomes is the run's
	var out []ui.Outcome
	p := plan.Plan{Project: "acme", Actions: []plan.Action{
		{Do: plan.Clone, Agent: "hub"}, {Do: plan.Start, Agent: "hub"}, {Do: plan.Resume, Agent: "lead"}, {Do: plan.Park, Agent: "steward"},
		{Do: plan.Wait, Agent: "builder-2"}, {Do: plan.Blocked, Agent: "builder-3"}, {Do: plan.Refused, Agent: "box"}, {Do: plan.Leave, Agent: "e2e"},
	}}
	kept, _ := keptPlan(t, func() int {
		toldPlan(p)
		out = ui.Outcomes()
		return 0
	})
	want := []ui.Outcome{
		{Name: "hub", Result: ui.ResultPlanned},
		{Name: "lead", Result: ui.ResultPlanned},
		{Name: "steward", Result: ui.ResultPlanned},
		{Name: "builder-2", Result: ui.ResultQueued, Reason: reasons.CauseQueued},
		{Name: "builder-3", Result: ui.ResultHeld, Reason: reasons.CauseNotReady},
		{Name: "box", Result: ui.ResultRefused, Reason: reasons.CauseRefused},
	}
	if !slices.Equal(out, want) {
		t.Errorf("told\n%+v\nwant\n%+v", out, want)
	}
	if kept.Project != "acme" || len(kept.Actions) != len(p.Actions) {
		t.Errorf("kept the plan %+v", kept)
	}
}

// A start of an agent its plan leaves alone is started where it runs
// already, and held for any other reason, never planned: a start of it does
// nothing.
//
// What it costs when this fails: a script waits for an agent to start that
// skein was never going to start.
func TestAStartThatLeavesItsAgentSaysHowItStands(t *testing.T) { //nolint:paralleltest // ui.Outcomes is the run's
	for reason, want := range map[string]ui.Outcome{
		"running, idle":        {Name: "hub", Result: ui.ResultStarted},
		plan.LaunchInFlight:    {Name: "hub", Result: ui.ResultHeld, Reason: reasons.CauseNotReady},
		"its state is unknown": {Name: "hub", Result: ui.ResultHeld, Reason: reasons.CauseNotReady},
	} {
		var out []ui.Outcome
		detailed(t, func() int {
			toldLeft("hub", reason)
			out = ui.Outcomes()
			return 0
		})
		if !slices.Equal(out, []ui.Outcome{want}) {
			t.Errorf("%s: told %+v, want %+v", reason, out, want)
		}
	}
}
