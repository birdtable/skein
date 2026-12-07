// Package enginecmd is the Command call's application half, below the
// commands: a plan's digest, a command's hand-off of its plan to the
// fleet's worker through the Engine and its wait for what was done, the
// worker's loop that takes each Command and says what it did, and a plan's
// results in the words the call carries. Its ports, the Engine's door and
// the worker's side of it, are handed in, never imported.
package enginecmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// Digest is p's actions, each its agent and what it does, in order, as a
// hash: what a caller was shown, which the worker's plan must match to be
// applied. A reason is left out, since it carries times and queue places
// that move while the plan is the same.
func Digest(p plan.Plan) string {
	h := sha256.New()
	for _, a := range p.Actions {
		_, _ = h.Write([]byte(a.Agent + "\x00" + a.Do + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Handed is what came of a Command handed on.
type Handed int

const (
	// NoWorker is a Command the Engine had no worker for, or an Engine that
	// is down: nothing was handed on, and the command applies its own round.
	NoWorker Handed = iota
	// Done is a Command the worker said it did, its answer what it did.
	Done
	// NotAnswered is a Command the Engine took and did not answer by the
	// bound: not ready, never a round of the command's own.
	NotAnswered
)

// Hand gives c to its fleet's worker through door and waits, until bound
// from now, for what was done. It is NoWorker only where nothing can have
// been taken: the socket could not be dialled, or the Engine refused the
// Command (no worker, a fleet it does not own, another contract). A
// Command sent whose answer then failed, or an Engine that went away while
// it was waited on, is NotAnswered with the error: it may be applied, so
// the command never applies it again itself. taken is called once the
// Engine took it, before the wait: the command lets go of what the worker
// needs to apply it, its round lock.
func Hand(ctx context.Context, door spec.EngineDoor, c spec.EngineCommand, now func() time.Time, bound time.Duration, taken func()) (spec.EngineApplied, Handed, error) {
	q, err := door.Apply(ctx, c)
	switch {
	case errors.Is(err, spec.ErrEngineNoWorker), errors.Is(err, spec.ErrEngineDown):
		return spec.EngineApplied{}, NoWorker, nil
	case err != nil:
		taken()
		return spec.EngineApplied{}, NotAnswered, err
	}
	taken()
	by := now().Add(bound)
	for left := bound; left > 0; left = by.Sub(now()) {
		a, done, err := door.Applied(ctx, q.ID, min(left, spec.EngineWaitMost))
		switch {
		case err != nil:
			return spec.EngineApplied{}, NotAnswered, err
		case done:
			return a, Done, nil
		}
	}
	return spec.EngineApplied{}, NotAnswered, nil
}

// Serve is a fleet's worker taking its Commands until ctx ends: each one
// done by do, and what do says it did told back. A call the Engine refuses
// or cannot take is tried again after retry; say is told why.
func Serve(ctx context.Context, cmds spec.EngineCommands, fleet string, do func(context.Context, spec.EngineCommand) spec.EngineApplied, retry time.Duration, say func(format string, a ...any)) {
	for ctx.Err() == nil {
		c, ok, err := cmds.Pending(ctx, fleet, spec.EngineWaitMost)
		if err == nil && ok {
			a := do(ctx, c)
			a.ID = c.ID
			err = cmds.Done(ctx, a)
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

// Outcome is what a worker did, ending on code: each line its apply wrote
// to the run log, the action it names done, or refused or failed with its
// reason. A line is a ledger.Line, handed in as the run log's writer took
// it; any other value is not one and is left out.
func Outcome(told []any, code int) spec.EngineApplied {
	out := spec.EngineApplied{Code: code, Actions: []spec.EngineAction{}}
	for _, v := range told {
		l, ok := v.(ledger.Line)
		if !ok {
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

// Nudged is a release's nudge that was made. It and the two below are lines
// Actions reads: told to the caller, never written to the run log.
func Nudged(agent, why string) any { return ledger.Line{Action: "nudged", Agent: agent, Reason: why} }

// NudgeFailed is a nudge that could not be made.
func NudgeFailed(agent, why string) any {
	return ledger.Line{Action: ledger.FailedAction, Agent: agent, Reason: why}
}

// NudgeRefused is a nudge the session's hook did not take.
func NudgeRefused(agent, why string) any {
	return ledger.Line{Action: ledger.Refused, Agent: agent, Reason: why}
}
