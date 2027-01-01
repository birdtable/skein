package process

// A hook's question: the engine answers it for any fleet whose database it
// can open by name, handed over or not. A guard's
// has the decision's row confirmed by skein-database before the answer leaves,
// so a guard gives no answer it has not recorded.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Decide answers one hook's question as the hook would, reading what the
// fleet's session reads with fleet's environment, giving put each event
// it records in doing so, and reading and writing its agents' bindings in
// binds, the fleet's own rows, nil where its database keeps none.
type Decide func(ctx context.Context, ask spec.HookAsk, fleet spec.Fleet, put PutEvent, binds spec.BindingRows) (spec.HookAnswer, error)

// PutEvent writes one event and its payload into the asked fleet's database.
type PutEvent = func(ctx context.Context, e spec.SpoolEvent, payload []byte) error

// decisions is a fleet's database as it keeps a guard's answers and the
// events recorded in giving them. Its writes are made in the order they came,
// one whose ctx has ended too: only the wait for it ends.
type decisions interface {
	PutDecision(ctx context.Context, d spec.Decision, events []spec.EventPut) error
	PutEvent(ctx context.Context, e spec.SpoolEvent, payload []byte) error
	DenyDecision(ctx context.Context, d spec.Decision) error
}

// inTime is what an answer needs to reach its hook: it is far under a
// guard's budget, and far over what writing a row and a local socket take.
const inTime = 5 * time.Second

// errTooLate is an answer the hook may no longer take: to the hook, an Engine
// that gave none in time.
var errTooLate = fmt.Errorf("%w: the answer was ready too late for the hook, which refuses the call", spec.ErrEngineSlow)

// Decide answers ask of the fleet its caller names (hookRows), the events recorded in
// answering it written into the fleet's database; which events are the hook's
// own is decide's to say. A guard's question also gets a row under its id
// (stored): an answer whose row is not confirmed inTime before the hook gives up
// is not given. The events of a guard's question go in with that row, one
// write for the call to wait on (heldEvents). A question to be answered alone
// reads no row and writes none. A deciding the hook's limit cut short is
// spec.ErrEngineSlow, whatever the call it stopped ended on.
func (f *Fleets) Decide(ctx context.Context, ask spec.HookAsk) (spec.HookAnswer, error) {
	var none spec.HookAnswer
	if f.decide == nil {
		return none, door.ErrHooksOwn
	}
	f.asking.Add(1)
	defer f.asking.Add(-1)
	if ask.ID == "" {
		return none, fmt.Errorf("%w: a question has an id", door.ErrInvalid)
	}
	if ask.AloneAfter > 0 {
		a, err := f.decide(ctx, ask, f.fleet(ask.Caller.Project), nil, nil)
		f.takeSoon(ctx, ask.Caller.Project)
		return a, err
	}
	rows, err := f.hookRows(ctx, ask.Caller.Project)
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
	until, cancel := answerBy(ctx, ask)
	defer cancel()
	put, held := record.PutEvent, &heldEvents{put: record.PutEvent}
	if ask.Guard != "" && f.keepUnsent != nil {
		put = held.hold
		defer f.keepHeld(held) // whatever ends the answer before they are stored
	}
	a, err := f.decide(until, ask, f.fleet(ask.Caller.Project), put, f.bindingsFor(ask.Caller.Project, rows))
	if ask.Guard == "" {
		// Its events were kept unsent, not written: they go in below every
		// request now, and no answer waits on them.
		f.takeSoon(ctx, ask.Caller.Project)
	}
	if err != nil && errors.Is(until.Err(), context.DeadlineExceeded) {
		return a, fmt.Errorf("%w: %w", spec.ErrEngineSlow, err)
	}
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
	d := spec.Decision{
		ID: ask.ID, Project: ask.Caller.Project, Machine: f.host, Agent: ask.Caller.Agent, Run: ask.Caller.Run,
		Rule: ask.Guard, Hook: ask.Event, Outcome: outcome, Asked: asked, Decided: f.now(),
	}
	if err := f.stored(until, record, d, held); err != nil {
		return none, err
	}
	return a, nil
}

// heldEvents are the events recorded in answering a guard's question, held
// until its decision is written with them. One recorded after that is put at
// once.
type heldEvents struct {
	put PutEvent

	mu     sync.Mutex
	events []spec.EventPut
	taken  bool
}

// hold is a PutEvent that holds e.
func (h *heldEvents) hold(ctx context.Context, e spec.SpoolEvent, payload []byte) error {
	h.mu.Lock()
	if !h.taken {
		h.events = append(h.events, spec.EventPut{Event: e, Payload: payload})
		h.mu.Unlock()
		return nil
	}
	h.mu.Unlock()
	return h.put(ctx, e, payload)
}

// take is the events held, which are the caller's from then on.
func (h *heldEvents) take() []spec.EventPut {
	h.mu.Lock()
	defer h.mu.Unlock()
	events := h.events
	h.events, h.taken = nil, true
	return events
}

// keepHeld keeps unsent what h still holds, for the take-in.
func (f *Fleets) keepHeld(h *heldEvents) { f.keepEach(h.take()) }

// keepEach keeps each of events unsent: its write with its decision failed,
// was given up on, or never began. One whose write is made all the same is
// the same row when it is taken in.
func (f *Fleets) keepEach(events []spec.EventPut) {
	for _, p := range events {
		if err := f.keepUnsent(p); err != nil {
			said(f.say)("the event %s of %s has no row and can't be kept for one: %v", p.Event.ID, p.Event.Project, err)
		}
	}
}

// stored writes d with the events h holds and waits for it until until ends.
// Events that are not written with it are kept unsent, and events the
// database refuses keep no decision out: it goes in without them. An error is
// an answer not to give, and the hook refuses the call: an allow is then
// followed by its deny, which nothing waits for, since the allow may still be
// stored after it. One the queue did not take is never stored, and has none.
func (f *Fleets) stored(until context.Context, record decisions, d spec.Decision, h *heldEvents) error {
	events := h.take()
	err := record.PutDecision(until, d, events)
	if err != nil && len(events) > 0 {
		f.keepEach(events)
		if errors.Is(err, spec.ErrRefusedRow) {
			err = record.PutDecision(until, d, nil)
		}
	}
	late, untaken := until.Err() != nil, errors.Is(err, spec.ErrQueueFull)
	switch {
	case err == nil && !late:
		return nil
	case late:
		err = errTooLate
	default:
		err = fmt.Errorf("the decision was not recorded, so it is not given: %w", err)
	}
	if d.Outcome != spec.DecisionAllow || untaken {
		return err
	}
	d.Outcome, d.Decided = spec.DecisionDeny, f.now()
	unwaited, cancel := context.WithCancel(until)
	cancel()
	if no := record.DenyDecision(unwaited, d); no != nil && !errors.Is(no, context.Canceled) && !errors.Is(no, context.DeadlineExceeded) {
		return fmt.Errorf("%w, and its row could not be corrected: %w", err, no)
	}
	return err
}

// ToolWaiting is whether Decide is answering a hook's question now, of any
// fleet. Every question counts: one too many only puts a compaction off.
func (f *Fleets) ToolWaiting() bool { return f.asking.Load() > 0 }

// hookRows is the database a hook's question of the fleet name is answered
// and recorded in: the one it has, or one made for a fleet this machine has
// set up. A fleet with neither is refused, naming the command that sets it up.
func (f *Fleets) hookRows(ctx context.Context, name string) (door.Rows, error) {
	rows, err := f.Ledger(ctx, name, false)
	if err != nil || rows != nil {
		return rows, err
	}
	known := false
	if f.registered != nil {
		if known, err = f.registered(name); err != nil {
			return nil, fmt.Errorf("whether %s is set up on this machine can't be read: %w", name, err)
		}
	}
	if !known {
		return nil, fmt.Errorf("%s %w. A person sets it up with: skein fleet init", name, spec.ErrFleetNotSetUp)
	}
	return f.Ledger(ctx, name, true)
}

// fleet is the fleet name, with the roster and the environment it was listed
// with where it is owned.
func (f *Fleets) fleet(name string) spec.Fleet {
	f.mu.Lock()
	defer f.mu.Unlock()
	return spec.Fleet{Name: name, File: f.owned[name].File, Env: f.env[name]}
}

// answerBy is ctx bounded by the time the hook gives up on ask, less inTime
// for a guard's, whose answer must be ready well before it.
func answerBy(ctx context.Context, ask spec.HookAsk) (context.Context, context.CancelFunc) {
	if ask.By.IsZero() {
		return ctx, func() {}
	}
	by := ask.By
	if ask.Guard != "" {
		by = by.Add(-inTime)
	}
	return context.WithDeadline(ctx, by)
}

// bindingsFor is the bindings of project's rows, nil for a database that
// keeps none, which reads every binding as unread. A binding the rows do not
// hold may be one a session's start kept unsent, so a read that finds none
// takes in what the fleet's hooks kept unsent, bounded by the ctx its read is given, and reads
// again; an answer that finds its binding takes in nothing. One that can't
// be taken in is said by the take-in's own loop.
func (f *Fleets) bindingsFor(project string, rows door.Rows) spec.BindingRows {
	b, ok := rows.(spec.BindingRows)
	if !ok {
		return nil
	}
	return takesIn{BindingRows: b, f: f, project: project}
}

// takesIn is BindingRows that takes in the fleet's unsent events before it
// says an agent has no binding.
type takesIn struct {
	spec.BindingRows
	f       *Fleets
	project string
}

// Binding is the agent's binding, read again after a take-in where it was
// not there.
func (t takesIn) Binding(ctx context.Context, project, agent string) (spec.Binding, error) {
	b, err := t.BindingRows.Binding(ctx, project, agent)
	if !errors.Is(err, spec.ErrNoBinding) {
		return b, err
	}
	t.f.TakeIn(ctx, t.project)
	return t.BindingRows.Binding(ctx, project, agent)
}
