//go:build cgo

package store

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An event to stamp is kept with the run, config and open step of its
// agent's binding only while that is its own session: once the agent is
// bound to another, or before it is bound at all, it is kept with none.
//
// What it costs when this fails: a session's last events, taken in after
// the next session was bound, are counted as the next one's run.
func TestAnEventIsStampedOnlyWhileItsSessionIsBound(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	stamp := func(id string) [3]string {
		t.Helper()
		e := spec.SpoolEvent{ID: id, TS: at, Project: "acme", Agent: "hub", Session: "s-1", Kind: spec.SpoolNative, Src: spec.SrcHook}
		if err := w.StampEvent(ctx, spec.EventToStamp{Event: e}); err != nil {
			t.Fatal(err)
		}
		var run, config, step sql.NullString
		if err := w.s.db.QueryRowContext(ctx, `SELECT run_id, config_version_id, step_id FROM events WHERE id = ?`, id).Scan(&run, &config, &step); err != nil {
			t.Fatal(err)
		}
		return [3]string{run.String, config.String, step.String}
	}
	bind := func(b spec.Binding) {
		t.Helper()
		b.Project, b.Agent, b.At = "acme", "hub", at
		if err := w.PutBinding(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	none := [3]string{}
	if got := stamp("e-unbound"); got != none {
		t.Errorf("with no binding the event is stamped %q, want nothing", got)
	}
	bind(spec.Binding{SessionID: "s-1", RunID: "run-1", Config: "c0ffee", Step: 4, InTurn: true})
	if got, want := stamp("e-turn"), [3]string{"run-1", "c0ffee", "s-1:4"}; got != want {
		t.Errorf("in its session's turn the event is stamped %q, want %q", got, want)
	}
	bind(spec.Binding{SessionID: "s-1", RunID: "run-1", Config: "c0ffee", Step: 4})
	if got, want := stamp("e-between"), [3]string{"run-1", "c0ffee", ""}; got != want {
		t.Errorf("between turns the event is stamped %q, want %q", got, want)
	}
	bind(spec.Binding{SessionID: "s-2", RunID: "run-2", Config: "c0ffee", Step: 1, InTurn: true})
	if got := stamp("e-late"); got != none {
		t.Errorf("with s-2 bound, s-1's event is stamped %q, want nothing", got)
	}
}

// An event that is no agent's, or that its hook stamped, is not one to
// stamp: the message is refused and nothing is written.
//
// What it costs when this fails: a run the hook knew is written over with
// whichever run the agent is on by then.
func TestAnEventStampedAlreadyIsRefusedAsOneToStamp(t *testing.T) {
	t.Parallel()
	w, at := fleetWriter(t), at0(t)
	e := spec.SpoolEvent{ID: "e-1", TS: at.Add(time.Second), Project: "acme", Agent: "hub", Session: "s-1", Kind: spec.SpoolNative, Src: spec.SrcHook}
	for name, change := range map[string]func(*spec.SpoolEvent){
		"with a run":     func(e *spec.SpoolEvent) { e.RunID = "run-1" },
		"with a step":    func(e *spec.SpoolEvent) { e.Step = "s-1:1" },
		"with a config":  func(e *spec.SpoolEvent) { e.ConfigVer = "c0ffee" },
		"of no agent":    func(e *spec.SpoolEvent) { e.Agent = "" },
		"of an instance": func(e *spec.SpoolEvent) { e.InstanceOf = "builder" },
		"not a hook's":   func(e *spec.SpoolEvent) { e.Src = "skein" },
	} {
		c := e
		change(&c)
		if err := w.StampEvent(t.Context(), spec.EventToStamp{Event: c}); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("an event %s: %v, want it refused", name, err)
		}
	}
	if n := eventRows(t, w, "e-1"); n != 0 {
		t.Errorf("the refused events left %d rows", n)
	}
}
