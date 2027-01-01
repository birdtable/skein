//go:build cgo

package main

import (
	"errors"
	"reflect"
	"slices"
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
