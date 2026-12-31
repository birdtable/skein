//go:build cgo

package store

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// startOf is session's start of the agent hub, and the binding it makes.
func startOf(id, session string, ts time.Time) (spec.SpoolEvent, spec.Binding) {
	return spec.SpoolEvent{ID: id, TS: ts, Project: "acme", Agent: "hub", Session: session, Kind: spec.SpoolSessionStart, Src: "hook"},
		spec.Binding{Project: "acme", Agent: "hub", SessionID: session, RunID: "run-of-" + session, At: ts}
}

// Two starts decided over the same binding and written side by side: one is
// kept, and the other is told which session is in its way and leaves
// nothing, its event's row neither.
//
// What it costs when this fails: two sessions both believe they are the
// agent, and a stop or a note reaches the wrong one.
func TestOfTwoStartsRacingForOneBindingOneWinsAndTheOtherIsToldWho(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	var over *spec.Binding
	for round := range 20 {
		ts := at.Add(time.Duration(round) * time.Minute)
		names := [2]string{"a" + ts.Format("1504"), "b" + ts.Format("1504")}
		var errs [2]error
		var wg sync.WaitGroup
		for i, name := range names {
			wg.Go(func() {
				e, b := startOf("e-"+name, "s-"+name, ts)
				errs[i] = w.BindSession(ctx, spec.SessionBind{Event: e, Bind: &b, Over: over})
			})
		}
		wg.Wait()
		won := 0
		if errs[0] != nil {
			won = 1
		}
		if errs[won] != nil {
			t.Fatalf("round %d: neither start was kept: %v, %v", round, errs[0], errs[1])
		}
		var way *spec.BindingInTheWay
		if !errors.As(errs[1-won], &way) || way.Held == nil || way.Held.SessionID != "s-"+names[won] {
			t.Fatalf("round %d: the other start was told %v, want s-%s in its way", round, errs[1-won], names[won])
		}
		held, err := w.Binding(ctx, "acme", "hub")
		if err != nil || held.SessionID != "s-"+names[won] {
			t.Fatalf("round %d: the agent is bound to %+v %v, want s-%s", round, held, err, names[won])
		}
		if n := eventRows(t, w, "e-"+names[1-won]); n != 0 {
			t.Fatalf("round %d: the refused start left %d rows of its event", round, n)
		}
		over = &held
	}
}

// A start whose event is kept already changes nothing, whatever binding is
// there now, and is not refused.
//
// What it costs when this fails: a start sent again after its answer was
// lost is told another is in its way, or binds the agent back.
func TestAStartKeptAlreadyChangesNothingAndIsNotRefused(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	e, b := startOf("e-1", "s-1", at)
	first := spec.SessionBind{Event: e, Bind: &b}
	if err := w.BindSession(ctx, first); err != nil {
		t.Fatal(err)
	}
	_, next := startOf("", "s-2", at.Add(time.Minute))
	if err := w.PutBinding(ctx, next); err != nil {
		t.Fatal(err)
	}
	if err := w.BindSession(ctx, first); err != nil {
		t.Errorf("the start sent again is refused: %v", err)
	}
	if held, err := w.Binding(ctx, "acme", "hub"); err != nil || held.SessionID != "s-2" {
		t.Errorf("the start sent again bound %+v %v, want s-2 left", held, err)
	}
}

// eventRows is how many rows the event id has.
func eventRows(t *testing.T, w *Writer, id string) (n int) {
	t.Helper()
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM events WHERE id = ?`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
