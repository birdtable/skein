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
// stopped, and a close R3 refused not_stopped over unsaved work. An action
// of no one agent, and a leave, tell nothing.
//
// What it costs when this fails: a --json run's agents say what the text
// form does not, or a script finds a result word no one wrote it for.
func TestEachAgentsResultIsTold(t *testing.T) { //nolint:paralleltest // ui.Outcomes is the run's
	was := ui.Outcomes
	t.Cleanup(func() { ui.Outcomes = was })
	ui.Outcomes = nil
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
	toldStop("one", stopOutcome{Closed: true})
	toldStop("two", stopOutcome{Code: ending.Code(ending.Refused)})
	want := []ui.Outcome{
		{Name: "hub", Result: ui.ResultStarted},
		{Name: "lead", Result: ui.ResultResumed},
		{Name: "builder-2", Result: ui.ResultNotStarted, Reason: reasons.CauseStartFailed},
		{Name: "builder-3", Result: ui.ResultQueued, Reason: reasons.CauseQueued},
		{Name: "steward", Result: ui.ResultParked},
		{Name: "box-1", Result: ui.ResultStarted},
		{Name: "box-2", Result: ui.ResultQueued, Reason: reasons.CauseQueued},
		{Name: "box-3", Result: ui.ResultRefused},
		{Name: "box-4", Result: ui.ResultNotStopped, Reason: reasons.CauseUnsavedWork},
		{Name: "one", Result: ui.ResultStopped},
		{Name: "two", Result: ui.ResultNotStopped, Reason: reasons.CauseUnsavedWork},
	}
	if !slices.Equal(ui.Outcomes, want) {
		t.Errorf("told\n%+v\nwant\n%+v", ui.Outcomes, want)
	}
	for _, o := range ui.Outcomes {
		if !slices.Contains(ui.Results(), o.Result) {
			t.Errorf("%s's result %q is off the closed set", o.Name, o.Result)
		}
	}
}
