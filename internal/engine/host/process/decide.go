package process

// A hook's question to a guard: the engine answers it for a fleet it owns
// and writes the decision's row before the answer leaves, so it gives no
// answer it has not recorded.

import (
	"context"
	"errors"
	"fmt"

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
}

// Decide answers ask when it is a guard's question of a fleet this engine
// owns, and puts its row under the question's id, the events recorded in answering
// it written beside it. Any other event is the
// hook's own. A row that can't be written is an error and no answer, which
// leaves the question with the hook.
func (f *Fleets) Decide(ctx context.Context, ask spec.HookAsk) (spec.HookAnswer, error) {
	var none spec.HookAnswer
	if f.decide == nil || ask.Guard == "" {
		return none, door.ErrHooksOwn
	}
	if ask.ID == "" {
		return none, fmt.Errorf("%w: a guard's question has an id", door.ErrInvalid)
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
	a, err := f.decide(ctx, ask, f.fleet(ask.Caller.Project), record.PutEvent)
	if err != nil {
		return none, err
	}
	outcome := spec.DecisionAllow
	switch a.Decision {
	case spec.HookAllow:
	case spec.HookRefuse:
		outcome = spec.DecisionDeny
	case spec.HookPrompt:
		outcome = spec.DecisionUnread
	}
	if err := record.PutDecision(ctx, spec.Decision{
		ID: ask.ID, Project: ask.Caller.Project, Machine: f.host, Agent: ask.Caller.Agent, Run: ask.Caller.Run,
		Rule: ask.Guard, Hook: ask.Event, Outcome: outcome, Asked: asked, Decided: f.now(),
	}); err != nil {
		return none, fmt.Errorf("the decision was not recorded, so it is not given: %w", err)
	}
	return a, nil
}

// fleet is the owned fleet name with the environment it was listed with.
func (f *Fleets) fleet(name string) spec.Fleet {
	f.mu.Lock()
	defer f.mu.Unlock()
	return spec.Fleet{Name: name, File: f.owned[name].File, Env: f.env[name]}
}
