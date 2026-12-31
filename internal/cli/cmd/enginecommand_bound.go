package cmd

// The bound on a Command the worker has in hand. The worker does a fleet's
// Commands one at a time, so one that never returned kept every later one
// of the fleet from being taken. Each runs as a step of its own: past its
// bound it is left behind, able to act no more, and answered as failed.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// commandStuck is how long an act under way as its Command ran past its
// bound is waited for, before the Command is answered without it.
const commandStuck = 30 * time.Second

// commandLimits is c's limits as a step. It has no grace: past its bound a
// Command that waits for the fleet's turn would go on without it.
var commandLimits = func(c spec.EngineCommand) step.Limits { //nolint:gochecknoglobals // a test's shorter bound
	return step.Limits{Limit: commandBound(c), Stuck: commandStuck}
}

// commandBound is how long c may take in the worker's hand: never less than
// its caller waits for it (enginecmd.Bound), and never as long as the
// Engine holds it. One that starts agents has the most, since a start may
// clone a repo first; a wait of c's own is added to the others'.
func commandBound(c spec.EngineCommand) time.Duration {
	const most = spec.EngineCommandHeld - spec.EngineCommandBound
	switch c.Command {
	case names.VerbStart, names.VerbUp, names.VerbRun, names.VerbRelease, lifeStart:
		return most
	}
	wait, _ := time.ParseDuration(c.Args[argWait]) //nolint:errcheck // absent or unreadable is no wait, as park reads it
	return min(spec.EngineApplyEach+min(max(wait, 0), most), most)
}

// CommandStacks writes why a Command was cut off, then every goroutine's
// stack, to the Engine's log: the one record of where it hung. Set by the
// binary's wiring; nil writes none.
var CommandStacks func(why string) //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// cutOff is a Command that did not end by itself within its bound.
type cutOff struct {
	bound time.Duration
	acts  int // its acts in flight as it was cut off
	stuck int // those that had not ended commandStuck later
}

// inHand runs do, c's work, as a step of its own, and is its exit code, or
// how it was cut off, with failed for its code. The fleet's turn is let go as
// it returns, but where an act of it is stuck, once that has ended. whose
// names c in the Engine's log.
func inHand(ctx context.Context, c spec.EngineCommand, whose string, do func(context.Context) int) (int, *cutOff) {
	l, code := commandLimits(c), 0
	cut := cutOff{bound: l.Limit}
	l.Late = func(acts int) { cut.acts = acts }
	l.After = func(p *step.Panic) { warned("%s panicked after it was answered: %v\n%s", whose, p.Value, p.Stack) }
	stacks := CommandStacks // read here: the goroutine the bound starts is waited for by no one
	err := step.Run(ctx, l, func(ctx context.Context) error {
		// at the bound, before the work it hung in ends for it
		defer context.AfterFunc(ctx, func() {
			if stacks != nil && errors.Is(context.Cause(ctx), step.ErrLeft) {
				stacks(fmt.Sprintf("%s ran past its bound of %s", whose, l.Limit))
			}
		})()
		code = do(ctx)
		return nil
	})
	if p, ok := errors.AsType[*step.Panic](err); ok {
		warned("%s panicked: %v\n%s", whose, p.Value, p.Stack)
		panic(p) // go.errors.3: the Command's own panic, handed on to its fleet's loop, which ends as it does for a round's
	}
	if err == nil {
		return code, nil
	}
	if s, ok := errors.AsType[*step.Stuck](err); ok {
		cut.stuck = s.Acts
	}
	return ending.Code(ending.Failed), &cut
}

// said is the cut as the last action of command's answer: what was applied,
// where some of it is named, and what was not or may be yet.
func (c cutOff) said(command string, some bool) spec.EngineAction {
	why := "it reported no action done, and nothing more of it is applied"
	if some {
		why = "what it did is named here, and nothing more of it is applied"
	}
	switch {
	case c.stuck > 0:
		why += fmt.Sprintf(", but %d of its actions had not ended and may still land: the fleet does nothing else until then", c.stuck)
	case c.acts > 0:
		why += ", but it was cut off inside an action, which may be partly applied"
	}
	return spec.EngineAction{Action: fmt.Sprintf("%s ran past its bound of %s", command, c.bound), Outcome: spec.EngineActionFailed, Reason: why}
}
