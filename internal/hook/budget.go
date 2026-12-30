package hook

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/app/hookask"
	"github.com/birdtable/skein/internal/kernel/reasons"
)

// Timeouts, in seconds, each the hook's own (hooks, timeout): hookask's
// table, which the small hook program reads too (hookask.Budget).
const (
	timeoutRecord = hookask.TimeoutRecord
	timeoutTool   = hookask.TimeoutTool
	timeoutBrief  = hookask.TimeoutBrief
	timeoutGuard  = hookask.TimeoutGuard
	timeoutEnd    = hookask.TimeoutEnd
	timeoutWake   = hookask.TimeoutWake
	timeoutBind   = hookask.TimeoutBind
	timeoutWait   = hookask.TimeoutWait
)

// margin is what an entry keeps of its budget for itself: Run's deadline is
// the budget less this, so the entry answers before the runtime would kill it.
// A var so a test can move it.
var margin = hookask.Margin //nolint:gochecknoglobals // a test moves it

// budgetOf is the budget in seconds of the entry for event and guard (the
// word after the event, "" on a plain entry): hookask's, which the plugin's
// hooks.json, Run's deadline and the small hook program all read, so they
// never differ.
func budgetOf(event, guard string) int { return hookask.Budget(event, guard) }

// deadlineOf is when the entry for event and guard, started at now, must
// have answered: its budget less margin, or, for an ask the small hook
// program handed on, that program's own deadline where it is earlier, since
// the runtime's timeout started with that program and not with this one.
func deadlineOf(event, guard string, handed *hookask.Handed, now time.Time) time.Time {
	deadline := now.Add(time.Duration(budgetOf(event, guard))*time.Second - margin)
	if handed != nil && !handed.By.IsZero() {
		deadline = hookask.Earliest(deadline, handed.By)
	}
	return deadline
}

// Run handles one event of one runtime and returns the exit code: 0, or 2
// where a wake asks the runtime to read stderr. guard is the word after the
// event on a closed PreToolUse entry. It runs under a deadline of the
// entry's budget less margin, handed to every read; at the deadline a
// recording entry exits 0 and a closed guard refuses, naming the budget,
// whatever a store is still doing (R9). An entry that asked the engine is no
// different: the plain PreToolUse entry, which answers alone when the engine
// is slow, exits 0 where even that did not finish, unless it was handed an
// ask whose cause refuses the call (refusedWith).
func Run(runtime, event, guard string, d Deps) int {
	budget := budgetOf(event, guard)
	ctx, cancel := context.WithDeadline(d.ctx(), deadlineOf(event, guard, d.Handed, time.Now()))
	defer cancel()
	d.Ctx = ctx
	done := make(chan int, 1)
	asked := asks(event, guard, d)
	go func() {
		if asked {
			done <- askEngine(runtime, event, guard, d)
			return
		}
		mine := d
		if event != EvSessionStart { // a start never asks the Engine: its brief has the tightest budget
			mine = d.sendsRows()
		}
		done <- run(runtime, event, guard, mine)
	}()
	select {
	case code := <-done:
		return code
	case <-ctx.Done():
	}
	if asked {
		if d.Handed != nil {
			if code, why, ok := refusedWith(d.Handed.Err(), d); ok {
				return unanswered(event, guard, code, why, nil, d) // known as it was handed, however late this is
			}
		}
		if alone(event, guard) {
			return 0 // R9: the plain entry's guards fail open, and nothing could decide in time
		}
		return unanswered(event, guard, reasons.CauseEngineSlow, noAnswer, nil, d) // the payload is the ask's, still reading it
	}
	if event == EvPreToolUse && guard != "" {
		return refuse(d, fmt.Sprintf("skein: the %s guard could not finish in %d s, so it refuses", guard, budget))
	}
	return 0
}
