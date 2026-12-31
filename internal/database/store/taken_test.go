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

// refusedAs fails unless err is kind and reads want.
func refusedAs(t *testing.T, err, kind error, want string) {
	t.Helper()
	if !errors.Is(err, kind) || err.Error() != want {
		t.Errorf("the refusal reads %q, want %q", err, want)
	}
}
