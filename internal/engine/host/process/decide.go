package process

// A hook's question: the engine answers it for a fleet it owns. A guard's
// has the decision's row written before the answer leaves, so a guard gives
// no answer it has not recorded.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Decide answers one hook's question as the hook would, reading what the
// fleet's session reads with fleet's environment, and giving put each event
// it records in doing so.
type Decide func(ctx context.Context, ask spec.HookAsk, fleet spec.Fleet, put PutEvent) (spec.HookAnswer, error)

// PutEvent writes one event and its payload into the asked fleet's database.
type PutEvent = func(ctx context.Context, e spec.SpoolEvent, payload []byte) error

// decisions is a fleet's database as it keeps a guard's answers and the
// events recorded in giving them.
type decisions interface {
	PutDecision(ctx context.Context, d spec.Decision) error
	PutEvent(ctx context.Context, e spec.SpoolEvent, payload []byte) error
	DenyDecision(ctx context.Context, d spec.Decision) error
}

// inTime is what an answer needs to reach its hook: it is far under a
// guard's budget, and far over what writing a row and a local socket take.
const inTime = 5 * time.Second

// errTooLate is an answer the hook may no longer take.
var errTooLate = errors.New("the answer was ready too late for the hook, which refuses the call")

// Decide answers ask of a fleet this engine owns, the events recorded in
// answering it written into the fleet's database; which events are the hook's
// own is decide's to say. A guard's question also gets a row under its id: one
// that can't be written is an error and no answer, and an answer ready within
// inTime of when the hook gives up is not given, its row saying deny, as the
// hook refused the call.
func (f *Fleets) Decide(ctx context.Context, ask spec.HookAsk) (spec.HookAnswer, error) {
	var none spec.HookAnswer
	if f.decide == nil {
		return none, door.ErrHooksOwn
	}
	if ask.ID == "" {
		return none, fmt.Errorf("%w: a question has an id", door.ErrInvalid)
	}
	rows, err := f.Rows(ask.Caller.Project)
	if err != nil {
		return none, err
	}
	record, ok := rows.(decisions)
	if !ok {
		return none, errors.New("the fleet's database keeps no decisions")
	}
	asked := ask.Started
	if asked.IsZero() {
		asked = f.now()
	}
	until := ctx
	if !ask.By.IsZero() && ask.Guard != "" {
		var cancel context.CancelFunc
		until, cancel = context.WithDeadline(ctx, ask.By.Add(-inTime))
		defer cancel()
	}
	a, err := f.decide(until, ask, f.fleet(ask.Caller.Project), record.PutEvent)
	if err != nil || ask.Guard == "" {
		return a, err
	}
	outcome := spec.DecisionAllow
	switch a.Decision {
	case spec.HookAllow:
		if until.Err() != nil {
			outcome = spec.DecisionDeny
		}
	case spec.HookRefuse:
		outcome = spec.DecisionDeny
	case spec.HookPrompt:
		outcome = spec.DecisionUnread
	}
	// Written whether or not the hook still waits: a write given up on may
	// still commit, and its row must be known to be corrected.
	write := context.WithoutCancel(ctx)
	d := spec.Decision{
		ID: ask.ID, Project: ask.Caller.Project, Machine: f.host, Agent: ask.Caller.Agent, Run: ask.Caller.Run,
		Rule: ask.Guard, Hook: ask.Event, Outcome: outcome, Asked: asked, Decided: f.now(),
	}
	if err := record.PutDecision(write, d); err != nil {
		return none, fmt.Errorf("the decision was not recorded, so it is not given: %w", err)
	}
	if until.Err() != nil {
		if outcome == spec.DecisionAllow {
			d.Outcome, d.Decided = spec.DecisionDeny, f.now()
			if err := record.DenyDecision(write, d); err != nil {
				return none, fmt.Errorf("%w, and its row could not be corrected: %w", errTooLate, err)
			}
		}
		return none, errTooLate
	}
	return a, nil
}

// fleet is the owned fleet name with the environment it was listed with.
func (f *Fleets) fleet(name string) spec.Fleet {
	f.mu.Lock()
	defer f.mu.Unlock()
	return spec.Fleet{Name: name, File: f.owned[name].File, Env: f.env[name]}
}
