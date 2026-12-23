package cmd

// What an agent's verb came to for each agent, told for a --json run's
// answer (the root prints it): from the plan an apply did or a dry run made,
// from the actions the Engine's worker said it did, and from a fleet stop's
// closes.

import (
	"cmp"
	"strings"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// reportsAs is fl, its project now the fleet a --json run's answer names.
func reportsAs(fl *crew) *crew {
	if fl.Roster != nil {
		ui.Fleet.Store(fl.Roster.Project)
	}
	return fl
}

// resultOf is the result an action of do comes to, with why where it has a
// cause: failed is whether it was tried and did not take, and "" for an
// action that comes to nothing of an agent's (leave).
func resultOf(do string, failed bool) (string, reasons.Token) {
	switch do {
	case plan.Start, plan.Restart, plan.Resume:
		switch {
		case failed:
			return ui.ResultNotStarted, reasons.CauseStartFailed
		case do == plan.Resume:
			return ui.ResultResumed, ""
		}
		return ui.ResultStarted, ""
	case plan.Queued, plan.Wait:
		return ui.ResultQueued, reasons.CauseQueued
	case plan.Blocked:
		return ui.ResultHeld, reasons.CauseNotReady
	case plan.Refused:
		return ui.ResultRefused, reasons.CauseRefused
	case plan.Sleep, plan.Park:
		if failed {
			return ui.ResultRefused, reasons.CauseFailed
		}
		return ui.ResultParked, ""
	}
	return "", ""
}

// toldApply tells what each action of p came to, by its do and whether
// its result in res failed, and gives res back.
func toldApply(p plan.Plan, res []plan.Result) []plan.Result {
	failed := map[string]bool{}
	for _, r := range res {
		failed[r.Agent] = r.Err != ""
	}
	for _, a := range p.Actions {
		if r, why := resultOf(a.Do, failed[a.Agent]); r != "" {
			ui.AddOutcome(a.Agent, r, why)
		}
	}
	return res
}

// toldPaused tells each agent an applied p left paused, which no action of
// its apply names.
func toldPaused(p plan.Plan) {
	for _, a := range p.Actions {
		if leftPaused(a) {
			ui.AddOutcome(a.Agent, ui.ResultParked, "")
		}
	}
}

// toldPlan tells what a dry run's p would come to for each agent it would
// act on or holds back, and keeps p for the answer.
func toldPlan(p plan.Plan) {
	ui.Detailed.Store(&ui.Detail{Plan: p})
	for _, a := range p.Actions {
		r, why := resultOf(a.Do, false)
		switch {
		case r == "":
			continue
		case !ui.Fell(r):
			r = ui.ResultPlanned
		}
		ui.AddOutcome(a.Agent, r, why)
	}
}

// toldLeft tells what a start of name that its plan leaves as it is, over
// reason, came to, a dry run's too: started, where it runs already, and
// held, where it is left down or what runs is not known to be it.
func toldLeft(name, reason string) {
	if strings.HasPrefix(reason, runningMark) {
		ui.AddOutcome(name, ui.ResultStarted, "")
		return
	}
	ui.AddOutcome(name, ui.ResultHeld, reasons.CauseNotReady)
}

// toldActions tells what each of xs the Engine's worker did came to, each
// of one agent's, by its ledger action.
func toldActions(xs []spec.EngineAction) {
	for _, x := range xs {
		if r, why := ledgerResult(x); x.Agent != "" && r != "" {
			ui.AddOutcome(x.Agent, r, why)
		}
	}
}

// ledgerResult is the result x, a line the worker's apply wrote, comes to,
// with why where it has a cause, and "" for one that is no agent's result
// (a clone, a worktree). A failure is a start's: the worker's applies are
// starts.
func ledgerResult(x spec.EngineAction) (string, reasons.Token) {
	switch action := strings.TrimSuffix(x.Action, " "+x.Agent); {
	case enginecmd.Unsaved(x):
		return ui.ResultNotStopped, reasons.CauseUnsavedWork
	case action == spec.LedgerStarted:
		return ui.ResultStarted, ""
	case action == spec.LedgerResumed:
		return ui.ResultResumed, ""
	case action == spec.LedgerQueued:
		return ui.ResultQueued, reasons.CauseQueued
	case action == spec.LedgerFailed:
		return ui.ResultNotStarted, reasons.CauseStartFailed
	case action == spec.LedgerClosed:
		return ui.ResultStopped, ""
	case action == spec.LedgerParked:
		return ui.ResultParked, ""
	case strings.HasPrefix(action, spec.LedgerRefused):
		return ui.ResultRefused, reasons.CauseRefused
	}
	return "", ""
}

// isDown is name down after a fleet's stop: ended by it, or found not
// running.
func (t *fleetTally) isDown(name string) {
	t.down = append(t.down, name)
	ui.AddOutcome(name, ui.ResultStopped, "")
}

// leftUp tells that a fleet's stop left name running, over why, or over the
// cause of code's kind where why is "".
func leftUp(name string, why reasons.Token, code int) {
	ui.AddOutcome(name, ui.ResultNotStopped, cmp.Or(why, words.ForKind(ending.KindOf(code))))
}
