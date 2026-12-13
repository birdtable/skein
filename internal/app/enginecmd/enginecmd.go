// Package enginecmd is the Command call's application half, below the
// commands: a command's hand-off of its plan to the
// fleet's worker through the Engine and its wait for what was done, the
// worker's loop that takes each Command and says what it did, and a plan's
// results in the words the call carries. Its ports, the Engine's door and
// the worker's side of it, are handed in, never imported.
package enginecmd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrUntaken is a Command an Engine that answered took nothing of: its
// refusal, or its worker's decline. Nothing was done.
var ErrUntaken = errors.New("the Engine took nothing, so nothing was done")

// Handed is what came of a Command handed on.
type Handed int

const (
	// NoWorker is a Command with no Engine running to take it, its error
	// spec.ErrEngineDown: a person's command starts the Engine and hands it
	// again, and refuses where it can't be started.
	NoWorker Handed = iota
	// Untaken is a Command an Engine that answered took nothing of, its
	// error ErrUntaken with why: the command refuses.
	Untaken
	// Done is a Command the worker said it did, its answer what it did.
	Done
	// NotAnswered is a Command the Engine took and did not answer by the
	// bound: not ready, never a round of the command's own.
	NotAnswered
)

// Told is what Hand tells its caller of a Command on the way.
type Told int

const (
	// Taken is a Command the Engine holds: a worker applies it.
	Taken Told = iota
	// Applying is a Command still unanswered past spec.EngineCommandBound,
	// by when one no worker took is answered not taken: a worker applies it.
	Applying
)

// Bound is how long a command waits for its Command of actions planned
// actions: the bound, or spec.EngineApplyEach for each action where that is
// longer, ended a bound before the engine lets go of the Command.
func Bound(actions int) time.Duration {
	return min(max(spec.EngineCommandBound, time.Duration(actions)*spec.EngineApplyEach), spec.EngineCommandHeld-spec.EngineCommandBound)
}

// Margin is how long a command with a wait of its own waits on a Command
// past the end of that wait: room for a stop's close, asked once the wait
// for its stand-down ran out.
const Margin = 30 * time.Second

// Within is bound, cut to what is left until by and Margin where that is
// less: a command with a wait of its own, ending at by, ends by then and
// Margin, not ready where the Engine has not answered. A zero by leaves
// bound as it is.
func Within(bound time.Duration, by, now time.Time) time.Duration {
	if by.IsZero() {
		return bound
	}
	return min(bound, max(by.Sub(now), 0)+Margin)
}

// Hand gives c to its fleet's worker through door and waits, for bound from
// now, for what was done: Bound of its planned actions, or less where the
// command's own wait leaves less. It is NoWorker only where nothing can have
// been taken: the socket could not be dialled, or the Engine refused the
// Command (no worker, a fleet it does not own, another contract). A
// Command sent whose answer then failed, or an Engine that went away while
// it was waited on, is NotAnswered with the error: it may be applied, so
// the command never applies it again itself. told is told Taken once the
// Engine took it, before the wait, and Applying once, where the wait goes
// past spec.EngineCommandBound.
func Hand(ctx context.Context, door spec.EngineDoor, c spec.EngineCommand, now func() time.Time, bound time.Duration, told func(Told)) (spec.EngineApplied, Handed, error) {
	q, err := door.Apply(ctx, c)
	switch {
	case errors.Is(err, spec.ErrEngineDown):
		return spec.EngineApplied{}, NoWorker, err
	case errors.Is(err, spec.ErrEngineNoWorker):
		return spec.EngineApplied{}, Untaken, fmt.Errorf("%w: %w", ErrUntaken, err)
	case err != nil:
		told(Taken)
		return spec.EngineApplied{}, NotAnswered, err
	}
	told(Taken)
	start, applying := now(), false
	for left := bound; left > 0; left = start.Add(bound).Sub(now()) {
		a, done, err := door.Applied(ctx, q.ID, min(left, spec.EngineWaitMost))
		switch {
		case err != nil:
			return spec.EngineApplied{}, NotAnswered, err
		case done && a.Declined != "":
			return a, Untaken, fmt.Errorf("%w: %s", ErrUntaken, a.Declined)
		case done:
			return a, Done, nil
		case !applying && now().Sub(start) >= spec.EngineCommandBound && now().Sub(start) < bound:
			applying = true
			told(Applying)
		}
	}
	return spec.EngineApplied{}, NotAnswered, nil
}

// Serve is a fleet's worker taking its Commands until ctx ends: each one
// done by do, and what do says it did told back. A Command in hand when ctx
// ends is done and told back still, past the end: nobody else applies it,
// and its caller waits on its answer. A call the Engine refuses or cannot
// take is tried again after retry; say is told why.
func Serve(ctx context.Context, cmds spec.EngineCommands, fleet string, do func(context.Context, spec.EngineCommand) spec.EngineApplied, retry time.Duration, say func(format string, a ...any)) {
	for ctx.Err() == nil {
		c, ok, err := cmds.Pending(ctx, fleet, spec.EngineWaitMost)
		if err == nil && ok {
			inHand := context.WithoutCancel(ctx)
			a := do(inHand, c)
			a.ID = c.ID
			err = cmds.Done(inHand, a)
		}
		if err == nil || ctx.Err() != nil {
			continue
		}
		say("the Engine's Commands for %s: %v; asking again in %s", fleet, err, retry)
		t := time.NewTimer(retry)
		select {
		case <-ctx.Done():
		case <-t.C:
		}
		t.Stop()
	}
}

// Serving is Serve with all but its context given, for Beside.
func Serving(cmds spec.EngineCommands, fleet string, do func(context.Context, spec.EngineCommand) spec.EngineApplied, retry time.Duration, say func(format string, a ...any)) func(context.Context) {
	return func(ctx context.Context) { Serve(ctx, cmds, fleet, do, retry, say) }
}

// Beside is rounds run on ctx with serve, a fleet's Serve, taking its
// Commands beside them, and rounds' answer once serve returned too: the end
// of rounds ends serve's asking, and a Command in hand is answered before
// Beside returns, so the worker's process exits after its answer.
func Beside(ctx context.Context, serve func(asking context.Context), rounds func(context.Context) int) int {
	asking, stop := context.WithCancel(ctx)
	served := make(chan struct{})
	go func() {
		defer close(served)
		serve(asking)
	}()
	code := rounds(ctx)
	stop()
	<-served
	return code
}

// Answer is a worker on call, for a fleet the Engine does not own: it takes
// the fleet's Commands as Serve does, and returns once a wait for the next
// one ends with none. It makes no round of its own.
func Answer(ctx context.Context, cmds spec.EngineCommands, fleet string, do func(context.Context, spec.EngineCommand) spec.EngineApplied, retry time.Duration, say func(format string, a ...any)) {
	ctx, idle := context.WithCancel(ctx)
	defer idle()
	Serve(ctx, endsIdle{cmds, idle}, fleet, do, retry, say)
}

// endsIdle is a worker's Commands that end its context at the first wait
// that ends with none.
type endsIdle struct {
	spec.EngineCommands
	idle context.CancelFunc
}

// Pending is the Commands' Pending, ending the worker where none came.
func (e endsIdle) Pending(ctx context.Context, fleet string, wait time.Duration) (spec.EngineCommand, bool, error) {
	c, ok, err := e.EngineCommands.Pending(ctx, fleet, wait)
	if err == nil && !ok {
		e.idle()
	}
	return c, ok, err
}

// Outcome is what a worker did, ending on code: each line its apply wrote
// to the run log, the action it names done, or refused or failed with its
// reason. A line is a ledger.Line or a spec.LedgerLine, handed in as the
// run log's writer took it, or a spec.EngineAction the worker's command
// said itself, kept as it is; any other value is left out, and so is a
// blocked start, whose line and finding are the plan's, which the caller
// printed before it handed on.
func Outcome(told []any, code int) spec.EngineApplied {
	out := spec.EngineApplied{Code: code, Actions: []spec.EngineAction{}}
	for _, v := range told {
		if a, ok := v.(spec.EngineAction); ok {
			out.Actions = append(out.Actions, a)
			continue
		}
		l, ok := v.(ledger.Line)
		if s, isSpec := v.(spec.LedgerLine); isSpec {
			l, ok = ledger.LineOf(s), true
		}
		if !ok || l.Action == ledger.Blocked {
			continue
		}
		act := spec.EngineAction{Action: strings.TrimSpace(l.Action + " " + l.Agent), Outcome: spec.EngineActionDone, Reason: l.Reason}
		switch l.Action {
		case ledger.FailedAction:
			act.Outcome = spec.EngineActionFailed
		case ledger.Queued, ledger.Refused, ledger.RefusedStop, ledger.Blocked, ledger.Expired, ledger.WithYou, ledger.WithYouPark:
			act.Outcome = spec.EngineActionRefused
		}
		out.Actions = append(out.Actions, act)
	}
	return out
}

// Queue is whether x is an agent the worker's apply queued, which Outcome
// reports as refused.
func Queue(x spec.EngineAction) bool {
	return strings.HasPrefix(x.Action, ledger.Queued+" ")
}

// Nudged is a release's nudge that was made. It and the two below are lines
// Actions reads: told to the caller, never written to the run log.
func Nudged(agent, why string) any { return ledger.Line{Action: "nudged", Agent: agent, Reason: why} }

// NudgeFailed is a nudge that could not be made.
func NudgeFailed(agent, why string) any {
	return ledger.Line{Action: ledger.FailedAction, Agent: agent, Reason: why}
}

// Refused is an act on agent that was refused, and why.
func Refused(agent, why string) any {
	return ledger.Line{Action: ledger.Refused, Agent: agent, Reason: why}
}
