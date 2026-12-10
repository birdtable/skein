package cmd

// What a run's last line names: the cause its ending gives, a cause a
// step on the way read of the Engine, or none, for a code another program
// gave. The root prints the line.

import (
	"errors"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// The causes the commands here name.
const (
	tokenQueued  = reasons.CauseQueued
	tokenUnsaved = reasons.CauseUnsavedWork
)

// passed is code, another program's exit code passed on as it is: a job's
// command, the forge program, or the hook's answer to its runtime, which
// reads its stderr. No reason line follows it.
func passed(code int) int {
	ui.Passed = true
	return code
}

// caused is what a hand-off to the Engine came to, with what it read of
// the Engine made the run's cause (engineCause): a later hand-off that got
// through clears it.
func caused(a spec.EngineApplied, h enginecmd.Handed, err error) (spec.EngineApplied, enginecmd.Handed, error) {
	ui.SetCause(engineCause(err))
	return a, h, err
}

// engineCause is the token for what err says of the Engine: down, or of
// another release, and "" for anything else. A Command the Engine took and
// did not answer has none: it may be applied, so running it again is not
// safe to say.
func engineCause(err error) reasons.Token {
	switch {
	case errors.Is(err, spec.ErrDoorMismatch):
		return reasons.CauseDoorMismatch
	case errors.Is(err, spec.ErrEngineDown):
		return reasons.CauseEngineDown
	case errors.Is(err, spec.ErrEngineSlow):
		return reasons.CauseEngineSlow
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
		e = e.Because(tokenUnsaved)
	}
	ui.End(e)
	return t.code
}
