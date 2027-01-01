//go:build cgo

package main

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// bindingsAlike has the bindings the Engine answers be the ones stored, and is
// whether it read the list of them again to answer.
func bindingsAlike(t *testing.T, a *asked, when string) (read bool) {
	t.Helper()
	a.sent()
	got, err := a.db.Bindings(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	read = slices.Contains(a.sent(), "Bindings")
	want, err := a.store.Bindings(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: answered %+v\nstored %+v", when, got, want)
	}
	return read
}

// A binding the Engine writes, as at each turn's start and end, is put into the
// list it holds as the store keeps it, and the list is not read again, whether
// skein-database's stream tells of the write before it is answered or after.
//
// What it costs when this fails: every turn of every agent has the Engine read
// every binding of the fleet, or it answers a row that is not the one stored.
func TestTheEnginesOwnBindingIsPutIntoTheListHeld(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	var late atomic.Bool
	var kept []spec.Moved
	a.store.Announce(func(moved []spec.Moved) {
		if late.Load() {
			kept = append(kept, moved...)
			return
		}
		a.db.Moved(moved)
	})
	at := time.Date(2026, 1, 3, 4, 4, 5, 123456789, time.FixedZone("", 3600))
	put := func(agent string, step int, pid *int) {
		t.Helper()
		b := spec.Binding{Project: "acme", Agent: agent, SessionID: "s-" + agent, PID: pid, Cwd: "/w", At: at, Step: step, InTurn: step%2 == 1}
		if err := a.db.PutBinding(t.Context(), b); err != nil {
			t.Fatal(err)
		}
	}
	put("builder-2", 0, new(7))
	bindingsAlike(t, a, "first read")
	for i, agent := range []string{"builder-2", "builder-3", "builder-1", "builder-2"} {
		for _, after := range []bool{false, true} {
			late.Store(after)
			var pid *int
			if after {
				pid = new(100 + i)
			}
			put(agent, 2*i+1, pid)
			if bindingsAlike(t, a, agent+", written") {
				t.Errorf("%s, told late %t: its own write had the list read again", agent, after)
			}
			a.db.Moved(kept)
			kept = nil
			if bindingsAlike(t, a, agent+", told of") {
				t.Errorf("%s, told late %t: the word of its own write had the list read again", agent, after)
			}
		}
	}
}

// A binding that moved any other way has the list read again before it is next
// answered: another writer's, another Engine's, a rename, and a write whose
// answer was lost.
//
// What it costs when this fails: a tool call is judged, and a stop made, by a
// binding that is no longer the agent's.
func TestABindingMovedOtherwiseIsReadAgain(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	ctx, at := t.Context(), time.Date(2026, 1, 3, 4, 4, 5, 0, time.UTC)
	a.store.Announce(a.db.Moved)
	binding := func(session string) spec.Binding {
		return spec.Binding{Project: "acme", Agent: "builder-1", SessionID: session, At: at}
	}
	if err := a.db.PutBinding(ctx, binding("s-1")); err != nil {
		t.Fatal(err)
	}
	bindingsAlike(t, a, "first read")
	for what, write := range map[string]func() error{
		"another writer's": func() error { return a.store.PutBinding(ctx, binding("s-2")) },
		"a rename":         func() error { return a.db.MoveBinding(ctx, "acme", "builder-1", "builder-9") },
	} {
		if err := write(); err != nil {
			t.Fatal(err)
		}
		if !bindingsAlike(t, a, what) {
			t.Errorf("%s: the list was not read again", what)
		}
	}
	a.db.Moved([]spec.Moved{{Project: "acme", Table: spec.MovedBindings, By: spec.SentWrite{Run: "another", Number: 1}}})
	if !bindingsAlike(t, a, "another Engine's") {
		t.Error("another Engine's write: the list was not read again")
	}
	var lost atomic.Bool
	a.store.Announce(nil) // the stream's word does not come either
	a.after(func(name string) error {
		if name == putBinding && lost.CompareAndSwap(false, true) {
			return errors.New("the answer is lost")
		}
		return nil
	})
	if err := a.db.PutBinding(ctx, binding("s-3")); err != nil {
		t.Fatal(err)
	}
	if !bindingsAlike(t, a, "a write answered at its second try") {
		t.Error("a write whose first answer was lost: the list was not read again")
	}
}

// A turn's start and end of 44 agents, each followed by a read of the
// bindings, has the list read from skein-database no time at all.
//
// What it costs when this fails: a busy fleet reads every binding once and
// more for each binding it writes.
func TestABusyFleetsTurnsReadNoBindingsAgain(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	a.store.Announce(a.db.Moved)
	at := time.Date(2026, 1, 3, 4, 4, 5, 0, time.UTC)
	turn := func(agent, step int) {
		t.Helper()
		b := spec.Binding{Project: "acme", Agent: fmt.Sprintf("builder-%d", agent), SessionID: "s", At: at, Step: step, InTurn: step%2 == 1}
		if err := a.db.PutBinding(t.Context(), b); err != nil {
			t.Fatal(err)
		}
		if _, err := a.db.Bindings(t.Context(), "acme"); err != nil {
			t.Fatal(err)
		}
	}
	for agent := range 44 {
		turn(agent, 0)
	}
	a.sent()
	for _, step := range []int{1, 2} { // a turn's start, then its end
		for agent := range 44 {
			turn(agent, step)
		}
	}
	reads := 0
	for _, name := range a.sent() {
		if name == "Bindings" {
			reads++
		}
	}
	if reads != 0 {
		t.Errorf("88 binding writes had the list read %d times, want none", reads)
	}
}

// A write whose first try fails, whose caller leaves, and which is stored only
// after the list was read again is in the list held once a later write is,
// though the stream tells of the later one alone, as a reader behind hears it.
// The queue sends it again, and no later write before it is answered.
//
// What it costs when this fails: that agent's binding is answered as it was
// before, until something else drops the list.
func TestAWriteItsCallerLeftIsNotMissedByALaterOne(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	var mu sync.Mutex
	var last []spec.Moved
	a.store.Announce(func(moved []spec.Moved) {
		mu.Lock()
		defer mu.Unlock()
		last = moved
	})
	at := time.Date(2026, 1, 3, 4, 4, 5, 0, time.UTC)
	binding := func(agent, session string) spec.Binding {
		return spec.Binding{Project: "acme", Agent: agent, SessionID: session, At: at}
	}
	if err := a.db.PutBinding(t.Context(), binding("builder-1", "s-1")); err != nil {
		t.Fatal(err)
	}
	ctx, leave := context.WithCancel(t.Context())
	var failed atomic.Bool
	a.do(func(name string) error {
		if name != putBinding || !failed.CompareAndSwap(false, true) {
			return nil
		}
		a.db.kept.bindings.drop()
		if _, err := a.db.Bindings(t.Context(), "acme"); err != nil {
			t.Error(err)
		}
		leave()
		return errors.New("not reached")
	})
	if err := a.db.PutBinding(ctx, binding("builder-1", "s-2")); !errors.Is(err, context.Canceled) {
		t.Fatalf("the write its caller left: %v", err)
	}
	if err := a.db.PutBinding(t.Context(), binding("builder-2", "s-3")); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	a.db.Moved(last)
	mu.Unlock()
	bindingsAlike(t, a, "after the later write")
}

// Facts sent while a binding is being written, which wait in a lane of their
// own, leave that binding's row to be put into the list held.
//
// What it costs when this fails: in a busy fleet, which sends facts for
// seconds on end, a turn's start or end has every binding read again.
func TestFactsSentBesideABindingLeaveItsRowHeld(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	a.store.Announce(a.db.Moved)
	ctx, at := t.Context(), time.Date(2026, 1, 3, 4, 4, 5, 0, time.UTC)
	binding := func(step int) spec.Binding {
		return spec.Binding{Project: "acme", Agent: "builder-1", SessionID: "s-1", At: at, Step: step}
	}
	if err := a.db.PutBinding(ctx, binding(0)); err != nil {
		t.Fatal(err)
	}
	bindingsAlike(t, a, "first read")
	a.do(func(name string) error {
		if name != putBinding {
			return nil
		}
		// the binding is under way: the facts go out and come back
		_, err := a.db.PutFacts(ctx, "acme", nil, nil)
		return err
	})
	if err := a.db.PutBinding(ctx, binding(1)); err != nil {
		t.Fatal(err)
	}
	if bindingsAlike(t, a, "written beside facts") {
		t.Error("the list was read again")
	}
}

// A binding whose sending panicked may be stored: the list is read again
// before it is next answered, and the binding's caller is told.
//
// What it costs when this fails: a tool call is judged by a binding that is no
// longer the agent's, for as long as the list is held.
func TestABindingWhoseSendingPanickedIsReadAgain(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	ctx, at := t.Context(), time.Date(2026, 1, 3, 4, 4, 5, 0, time.UTC)
	binding := func(session string) spec.Binding {
		return spec.Binding{Project: "acme", Agent: "builder-1", SessionID: session, At: at}
	}
	if err := a.db.PutBinding(ctx, binding("s-1")); err != nil {
		t.Fatal(err)
	}
	bindingsAlike(t, a, "first read")
	a.after(func(name string) error {
		if name == putBinding {
			panic("after it is stored")
		}
		return nil
	})
	if err := a.db.PutBinding(ctx, binding("s-2")); err == nil {
		t.Error("its caller was told that it is stored")
	}
	if !bindingsAlike(t, a, "a write whose sending panicked") {
		t.Error("the list was not read again")
	}
}
