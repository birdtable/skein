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
	"github.com/birdtable/skein/internal/kernel/names"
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

// engineCause is the token for what err says of the Engine or of
// skein-database, and "" where it says nothing of whether either answers.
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
	case errors.Is(err, spec.ErrDatabaseDown):
		return reasons.CauseDatabaseDown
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

// parkCause is the cause of a refused park of a, as fl last read it: an
// agent that is not idle, and "" for any other.
func parkCause(fl *crew, a plan.Agent) reasons.Token {
	if fl.NotIdle(a) {
		return reasons.CauseNotIdle
	}
	return ""
}

// applyFailed is an apply's end where some of its actions failed: what came of
// each, counted, and the line that tries again. fell are the agents whose
// start did not take, which is then its cause, and kept is how many others
// were not put down.
func applyFailed(started, held, kept int, fell []string) ui.Ending {
	what := startedWords(started, held)
	if len(fell) > 0 {
		what += fmt.Sprintf(", %d failed", len(fell))
	}
	if kept > 0 {
		what += fmt.Sprintf(", %d not put down", kept)
	}
	if len(fell) == 0 {
		return ui.Failed(what)
	}
	again := names.Tool + " " + names.Up
	if len(fell) == 1 {
		again = names.Tool + " " + names.Start + " " + fell[0]
	}
	return ui.TryAgain(what, again).Because(reasons.CauseStartFailed)
}

// startedWords is a run's starts counted: "3 started, 10 queued".
func startedWords(started, held int) string {
	if held == 0 {
		return fmt.Sprintf("%d started", started)
	}
	return fmt.Sprintf("%d started, %d queued", started, held)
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
	if t.unsaved {
		summary += "; unsaved work is left as it is, with its agent running"
	}
	e := ui.NeedsYou(summary, again+" asks the rest again")
	if t.unsaved {
		e = e.Because(reasons.CauseUnsavedWork)
	}
	ui.End(e)
	return t.code
}
