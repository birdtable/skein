package cmd

// What a run's last line names: the cause its ending gives, or none, for a
// code another program gave. The root prints the line. A cause is named
// where the run ends, never on the way: a command that went on past an
// Engine that was down is not failed by it.

import (
	"errors"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// passed is code, another program's exit code passed on as it is: a job's
// command, the forge program, or the hook's answer to its runtime, which
// reads its stderr. No reason line follows it.
func passed(code int) int {
	ui.Passed.Store(true)
	return code
}

// because is code, a run's end that is no ui.Ending (Die's, or a line of its
// own), with t its cause; "" leaves the token to code's kind.
func because(t reasons.Token, code int) int {
	ui.Cause.Store(t)
	return code
}

// engineCause is the token for what err says of the Engine, and "" where it
// says nothing of whether the Engine runs or answers.
func engineCause(err error) reasons.Token {
	switch {
	case errors.Is(err, spec.ErrDoorMismatch):
		return reasons.CauseDoorMismatch
	case errors.Is(err, spec.ErrEngineRestarting):
		return reasons.CauseEngineRestarting
	case errors.Is(err, spec.ErrEngineSlow):
		return reasons.CauseEngineSlow
	case errors.Is(err, spec.ErrEngineDown):
		return reasons.CauseEngineDown
	}
	return ""
}

// sentCause is engineCause for a Command the Engine may have taken before it
// failed with err: one it took may yet be applied, so no cause that calls
// running it again safe is named.
func sentCause(err error) reasons.Token {
	if t := engineCause(err); words.RetryOf(t) == words.RetryNo {
		return t
	}
	return ""
}

// stopCause is the cause of a stop the worker refused, from its last action:
// unsaved work, where its reason is R3's, and "" for any other.
func stopCause(last spec.EngineAction) reasons.Token {
	if strings.HasPrefix(last.Reason, r3Before) && strings.HasSuffix(last.Reason, r3After) {
		return reasons.CauseUnsavedWork
	}
	return ""
}

// planCause is the cause of a plan's exit over what p would change: the
// queue, where all it holds is starts a guard holds, and "" where it has
// anything to do, or a start it refuses or blocks.
func planCause(p plan.Plan) reasons.Token {
	held := p.Count(plan.Queued, plan.Wait)
	if held > 0 && len(p.Changes) == 0 && held+p.Count(plan.Leave) == len(p.Actions) {
		return reasons.CauseQueued
	}
	return ""
}

// parkCause is the cause of a refused park of a, as fl last read it: an
// agent that is not idle, and "" for any other.
func parkCause(fl *crew, a plan.Agent) reasons.Token {
	if fl.NotIdle(a) {
		return reasons.CauseNotIdle
	}
	return ""
}

// applyFailed is an apply's end where failed of its of actions failed,
// notStarted of them starts: a start that did not take is its cause.
func applyFailed(failed, notStarted, of int) ui.Ending {
	e := ui.Failed(fmt.Sprintf("%d of %d actions failed; each is in the ledger", failed, of))
	if notStarted > 0 {
		e = e.Because(reasons.CauseStartFailed)
	}
	return e
}

// closingReason is e as the worker tells its caller: its sentence, its
// next line and its token, a line each.
func closingReason(e ui.Ending) string {
	return e.What() + "\n" + e.Next() + "\n" + string(e.Reason())
}

// closingWords is the ending a worker's closing words of word and reason
// stand for; words from a worker that sent no token name none.
func closingWords(word, reason string) ui.Ending {
	what, rest, _ := strings.Cut(reason, "\n")
	next, token, _ := strings.Cut(rest, "\n")
	return ui.Worded(word, what, next).Because(reasons.Token(token))
}

// endRefused is a fleet stop's end where some were left running: each said,
// then the summary with the line that asks the rest again, naming unsaved
// work as its cause where any was left for it (R3).
func (t *fleetTally) endRefused(summary, again string) int {
	for _, r := range t.refused {
		con.Info("%s", con.Attn(r))
	}
	e := ui.NeedsYou(summary, again+" asks the rest again")
	if t.unsaved {
		e = e.Because(reasons.CauseUnsavedWork)
	}
	ui.End(e)
	return t.code
}
