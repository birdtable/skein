package hook

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/reasons"
)

// Timeouts, in seconds, each the hook's own (hooks, timeout). Recording is
// D1's 2 seconds; a plain tool call's entry keeps that window for its first
// ask and holds 12, room to wait out an Engine's restart (askengine.go,
// restartWait) before it refuses; SessionStart reads git for the brief; a gate may fetch
// the phase within a fetch's limit, tried twice (D6, B-496), and then read
// what a push carries;
// SessionEnd shares the runtime's 1.5 second budget; the stop's wait lasts a
// day, past which a session at its prompt waits for FileChanged alone.
const (
	timeoutRecord = 2
	timeoutTool   = 12
	timeoutBrief  = 10
	timeoutGuard  = 40
	timeoutEnd    = 1
	timeoutWake   = 5
	timeoutWait   = 86400
)

// margin is what an entry keeps of its budget for itself: Run's deadline is
// the budget less this, so the entry answers before the runtime would kill it.
// A var so a test can move it.
var margin = 500 * time.Millisecond //nolint:gochecknoglobals // a test moves it

// budgetOf is the budget in seconds of the entry for event and guard (the
// word after the event, "" on a plain entry). The plugin's hooks.json and
// Run's deadline both read it, so the two never differ.
func budgetOf(event, guard string) int {
	switch {
	case event == EvPreToolUse && guard != "":
		return timeoutGuard
	case event == EvPreToolUse:
		return timeoutTool
	case event == EvSessionStart && guard == WakeAtBind:
		return timeoutWake
	case event == EvStop && guard == WaitAtStop:
		return timeoutWait
	case event == EvSessionStart:
		return timeoutBrief
	case event == EvSessionEnd:
		return timeoutEnd
	case event == EvFileChanged:
		return timeoutWake
	}
	return timeoutRecord
}

// Run handles one event of one runtime and returns the exit code: 0, or 2
// where a wake asks the runtime to read stderr. guard is the word after the
// event on a closed PreToolUse entry. It runs under a deadline of the
// entry's budget less margin, handed to every read; at the deadline a
// recording entry exits 0 and a closed guard refuses, naming the budget,
// whatever a store is still doing (R9). An entry that asked the engine is no
// different: the plain PreToolUse entry, which answers alone when the engine
// is slow, exits 0 where even that did not finish.
func Run(runtime, event, guard string, d Deps) int {
	budget := budgetOf(event, guard)
	ctx, cancel := context.WithTimeout(d.ctx(), time.Duration(budget)*time.Second-margin)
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
