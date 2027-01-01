//go:build cgo

package main

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A guard's decision, the write of every guarded tool call, moves the ledger
// alone: what is held of the agents is answered after it with no question.
//
// What it costs when this fails: each shell call of a busy fleet has the next
// round read every list of the agents again.
func TestADecisionLeavesWhatIsHeldOfTheAgents(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	names := a.fleetOf(t, 2)
	everyRow(t, a.db)
	want := heldAnswers(t, a.db, names)
	a.sent()
	ctx, at := t.Context(), time.Date(2026, 1, 3, 3, 4, 5, 0, time.UTC)
	d := spec.Decision{ID: "d-1", Project: "acme", Machine: "box", Agent: "builder-1", Outcome: spec.DecisionAllow, Asked: at, Decided: at}
	for _, put := range []func(context.Context, spec.Decision) error{
		func(ctx context.Context, d spec.Decision) error { return a.db.PutDecision(ctx, d, nil) }, a.db.DenyDecision,
	} {
		if err := put(ctx, d); err != nil {
			t.Fatal(err)
		}
		what := a.sent()
		if got := heldAnswers(t, a.db, names); !reflect.DeepEqual(got, want) {
			t.Errorf("after %q the agents read %+v, want %+v", what, got, want)
		}
		if asked := a.sent(); len(asked) != 0 {
			t.Errorf("after %q the database was asked %q again, want nothing", what, asked)
		}
	}
}
