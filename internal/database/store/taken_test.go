//go:build cgo

package store

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A move of a binding or of configs onto an agent that has one, and a second
// notice on one key, are each refused with the row that is there, and in the
// words the socket's client knows the refusal by.
//
// What it costs when this fails: who was refused asks again to learn why, and
// decides over a row that has moved since.
func TestAWriteWhosePlaceIsTakenIsToldTheRowThere(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)

	bound := spec.Binding{Project: "acme", Agent: "hub", SessionID: "s-1", At: at}
	for _, b := range []spec.Binding{bound, {Project: "acme", Agent: "builder-1", SessionID: "s-2", At: at}} {
		if err := w.PutBinding(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	there, err := w.Binding(ctx, "acme", "hub")
	if err != nil {
		t.Fatal(err)
	}
	err = w.MoveBinding(ctx, "acme", "builder-1", "hub")
	if taken, _ := errors.AsType[*spec.BindingTaken](err); taken == nil || !reflect.DeepEqual(taken.Held, there) {
		t.Errorf("a move onto a bound agent: %v, want %+v in its way", err, there)
	}
	refusedAs(t, err, spec.ErrRefusedRow, "the record refuses the row as given: hub has a binding already")

	config := func(agent, key string, at time.Time, started bool) spec.ConfigRow {
		return spec.ConfigRow{Project: "acme", Agent: agent, Kind: spec.ConfigEffective, Key: key, Body: json.RawMessage(`{}`), At: at, Started: started}
	}
	for _, c := range []spec.ConfigRow{config("hub", "aaaaaaaaaaa1", at, false), config("hub", "aaaaaaaaaaa2", at.Add(time.Minute), true), config("builder-1", "aaaaaaaaaaa3", at, true)} {
		if err := w.PutConfig(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	latest := config("hub", "aaaaaaaaaaa2", at.Add(time.Minute), true)
	latest.Body = nil
	err = w.MoveConfigs(ctx, "acme", "builder-1", "hub")
	if taken, _ := errors.AsType[*spec.ConfigsTaken](err); taken == nil || !reflect.DeepEqual(taken.Held, latest) {
		t.Errorf("a move onto an agent with configs: %v, want %+v in its way", err, latest)
	}
	refusedAs(t, err, spec.ErrRefusedRow, "the record refuses the row as given: hub has configs already")

	first := spec.Notice{Project: "acme", Ask: "hub|stalled", Step: 1, Channel: "push", To: "operator", Kind: "info", Agent: "hub",
		Text: "hub stalled", State: spec.NoticeClosed, Due: at, Closed: at.Add(time.Minute), Created: at, Attempts: 1}
	if err := w.AddNotice(ctx, first); err != nil {
		t.Fatal(err)
	}
	second := first
	second.State, second.Text = spec.NoticeHeld, "hub stalled again"
	err = w.AddNotice(ctx, second)
	if taken, _ := errors.AsType[*spec.NoticeTaken](err); taken == nil || !reflect.DeepEqual(taken.Held, first) {
		t.Errorf("a second notice on one key: %v, want %+v in its way", err, first)
	}
	refusedAs(t, err, spec.ErrNoticeExists, spec.ErrNoticeExists.Error()+": hub|stalled step 1 to operator on push")
}

// An ask's second answer, a denial with no allow to turn and a hold under a
// person's stop are each told the row that stands, which stays as it was. A
// write sent again is done, with nothing in its way, and the ports that say
// nothing of it still say nothing.
//
// What it costs when this fails: who answered second believes its answer
// decided, and who parked an agent believes a note can wake it.
func TestAWriteThatLeavesARowStandingIsToldIt(t *testing.T) {
	t.Parallel()
	w, ctx, at := openChained(t), t.Context(), at0(t)

	first := spec.HeldNote{Project: "acme", Machine: "box", Agent: "builder-2",
		ID: "send-1", At: at, From: "lead", Text: "take the second", Decides: "builder-2|ask", Opinion: "arch"}
	second := first
	second.ID, second.From, second.Text, second.Opinion = "send-2", "hub", "take the first", ""
	stands := &spec.AskAnswer{Ask: first.Decides, By: "lead", Opinion: "arch", At: at}
	for _, c := range []struct {
		name string
		note spec.HeldNote
		want *spec.AskAnswer
	}{{"the first answer", first, nil}, {"the first sent again", first, nil}, {"a second answer", second, stands}} {
		if got, err := w.KeepNote(ctx, c.note); err != nil || !reflect.DeepEqual(got.Stands, c.want) {
			t.Errorf("%s: %+v (%v), want %+v to stand", c.name, got.Stands, err, c.want)
		}
	}
	if held, err := w.HeldNotes(ctx, "acme", "box", "builder-2"); err != nil || len(held) != 2 {
		t.Errorf("the inbox holds %d notes (%v), want both", len(held), err)
	}

	decision := func(id, outcome string) spec.Decision {
		return spec.Decision{ID: id, Project: "acme", Machine: "box", Outcome: outcome, Asked: at}
	}
	for _, d := range []spec.Decision{decision("q1", spec.DecisionAllow), decision("q2", spec.DecisionUnread)} {
		if err := w.PutDecision(ctx, d, nil); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := w.TurnToDeny(ctx, decision("q1", spec.DecisionDeny)); err != nil {
			t.Errorf("an allow turned to deny: %v", err)
		}
	}
	for id, outcome := range map[string]string{"q2": spec.DecisionUnread, "q3": ""} {
		err := w.TurnToDeny(ctx, decision(id, spec.DecisionDeny))
		if way, _ := errors.AsType[*spec.DecisionInTheWay](err); way == nil || way.ID != id || way.Outcome != outcome {
			t.Errorf("a denial of %s: %v, want %q in its way", id, err, outcome)
		}
		if err := w.DenyDecision(ctx, decision(id, spec.DecisionDeny)); err != nil {
			t.Errorf("DenyDecision of %s: %v, want no error", id, err)
		}
	}

	stop := spec.StopHold{Project: "acme", Agent: "hub", By: "stop", At: at}
	park := func(agent string) spec.StopHold {
		return spec.StopHold{Project: "acme", Agent: agent, By: "park", At: at, Reason: "parked"}
	}
	if stops, err := w.KeepHolds(ctx, []spec.StopHold{stop}, true); err != nil || stops != nil {
		t.Errorf("a person's stop met %+v (%v), want nothing", stops, err)
	}
	if stops, err := w.KeepHolds(ctx, []spec.StopHold{park("builder-1"), park("hub")}, false); err != nil || !reflect.DeepEqual(stops, []spec.StopHold{stop}) {
		t.Errorf("two parks met %+v (%v), want the stop of hub", stops, err)
	}
	if got, err := w.Holds(ctx, "acme"); err != nil || !reflect.DeepEqual(got, []spec.StopHold{park("builder-1"), stop}) {
		t.Errorf("the holds are %+v (%v), want builder-1 parked and hub's stop as it was", got, err)
	}
}

// refusedAs fails unless err is kind and reads want.
func refusedAs(t *testing.T, err, kind error, want string) {
	t.Helper()
	if !errors.Is(err, kind) || err.Error() != want {
		t.Errorf("the refusal reads %q, want %q", err, want)
	}
}
