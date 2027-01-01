//go:build cgo

package main

import (
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A binding's write has the bindings asked for again, and no other list; a
// session's start, its agent's row too. Every turn's start and end is one.
//
// What it costs when this fails: with a busy fleet each turn has
// skein-database read the fleet's notes, holds and notices again, which
// nothing moved.
func TestABindingsWriteDropsOnlyWhatItMoves(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	names := a.fleetOf(t, 2)
	ctx, at := t.Context(), time.Date(2026, 1, 3, 3, 4, 5, 0, time.UTC)
	start := spec.SpoolEvent{ID: "e-start", Project: "acme", Agent: "builder-1", Session: "s-2", Machine: "box", Kind: "session_start", Src: "hook", TS: at}
	for _, c := range []struct {
		what  string
		write func() error
		want  []string
	}{
		{"a turn's binding", func() error {
			return a.db.PutBinding(ctx, spec.Binding{Project: "acme", Agent: "builder-1", SessionID: "s-1", Step: 1, InTurn: true, At: at})
		}, nil}, // the Engine puts its own row into the list it holds
		{"a rename", func() error { return a.db.MoveBinding(ctx, "acme", "builder-2", "builder-3") }, []string{"Bindings"}},
		{"a session's start", func() error {
			over, err := a.db.Binding(ctx, "acme", "builder-1")
			if err != nil {
				return err
			}
			return a.db.BindSession(ctx, spec.SessionBind{Event: start, Over: &over,
				Bind: &spec.Binding{Project: "acme", Agent: "builder-1", SessionID: "s-2", At: at}})
		}, []string{"AgentStates", "Bindings"}},
	} {
		heldAnswers(t, a.db, names)
		a.sent()
		if err := c.write(); err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		a.sent()
		heldAnswers(t, a.db, names)
		if got := slices.Sorted(slices.Values(a.sent())); !slices.Equal(got, c.want) {
			t.Errorf("after %s it asked %v, want %v", c.what, got, c.want)
		}
	}
}
