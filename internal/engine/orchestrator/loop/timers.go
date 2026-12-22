package loop

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// Timers are a fleet's clocked rules, one timer for each agent and rule. The
// set keeps no row: each reading of the fleet or of an agent sets its timers
// again, so the first after the Engine's start sets them from the record. It
// sleeps until its earliest timer, and with none until one is set.
type Timers struct {
	mu    sync.Mutex
	set   map[timerKey]spec.Clocked
	moved chan struct{} // holds one word that the earliest may have changed
}

// timerKey is one timer: Source is the reader that set it, which alone
// replaces it.
type timerKey struct{ source, agent, rule, ref string }

// NewTimers is a set with no timer.
func NewTimers() *Timers {
	return &Timers{set: map[timerKey]spec.Clocked{}, moved: make(chan struct{}, 1)}
}

// Set puts clocks in place of every timer source set for agents, nil for
// all of its timers: one that clocks does not hold is cancelled. A clock
// already due fires at once, and one with no time is none.
func (t *Timers) Set(source string, agents []string, clocks []spec.Clocked) {
	t.mu.Lock()
	for k := range t.set {
		if k.source == source && (agents == nil || slices.Contains(agents, k.agent)) {
			delete(t.set, k)
		}
	}
	for _, c := range clocks {
		if !c.At.IsZero() {
			t.set[timerKey{source, c.Agent, c.Rule, c.Ref}] = c
		}
	}
	t.mu.Unlock()
	t.wake()
}

// Later sets the one timer c for source, or puts it off to c's time: one
// already set for later stands.
func (t *Timers) Later(source string, c spec.Clocked) {
	k := timerKey{source, c.Agent, c.Rule, c.Ref}
	t.mu.Lock()
	was, ok := t.set[k]
	if !ok || c.At.After(was.At) {
		t.set[k] = c
	}
	t.mu.Unlock()
	if !ok {
		t.wake() // one put off needs no wake: Run finds nothing due at its old time
	}
}

// Drop cancels source's timer for c's agent and rule where it is set for
// c's time or sooner.
func (t *Timers) Drop(source string, c spec.Clocked) {
	k := timerKey{source, c.Agent, c.Rule, c.Ref}
	t.mu.Lock()
	defer t.mu.Unlock()
	if was, ok := t.set[k]; ok && !was.At.After(c.At) {
		delete(t.set, k)
	}
}

// wake has Run read its earliest timer again, without waiting on it.
func (t *Timers) wake() {
	select {
	case t.moved <- struct{}{}:
	default:
	}
}

// Next is when the earliest timer fires, zero with none set.
func (t *Timers) Next() time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	var next time.Time
	for _, c := range t.set {
		if next.IsZero() || c.At.Before(next) {
			next = c.At
		}
	}
	return next
}

// Run fires each timer once at its time, taken out of the set first, so
// what fire sets again stands. It returns when ctx ends.
func (t *Timers) Run(ctx context.Context, fire func(context.Context, spec.Clocked)) {
	for {
		var due <-chan time.Time
		if next := t.Next(); !next.IsZero() {
			due = time.After(time.Until(next))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.moved:
		case <-due:
			for _, c := range t.take(time.Now()) {
				fire(ctx, c)
			}
		}
	}
}

// Trigger runs t for a fleet's rounds: each timer that comes due is an event
// of its agent, whose round reads that agent alone.
func (t *Timers) Trigger(ctx context.Context, ch chan<- plan.Event) {
	t.Run(ctx, func(ctx context.Context, c spec.Clocked) {
		select {
		case ch <- plan.Event{Agent: c.Agent, What: c.Rule, Why: c.Why}:
		case <-ctx.Done():
		}
	})
}

// take takes the timers due at now out of the set, the first due first.
func (t *Timers) take(now time.Time) []spec.Clocked {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []spec.Clocked
	for k, c := range t.set {
		if !c.At.After(now) {
			out = append(out, c)
			delete(t.set, k)
		}
	}
	slices.SortFunc(out, func(a, b spec.Clocked) int {
		return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.Agent, b.Agent), cmp.Compare(a.Rule, b.Rule))
	})
	return out
}
