package edges

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubNotifier is a Notifier that answers what the test sets.
type stubNotifier struct {
	routes []spec.Route
	err    error
	calls  int
}

func (*stubNotifier) Name() string           { return "stub" }
func (s *stubNotifier) Routes() []spec.Route { return s.routes }
func (s *stubNotifier) Send(_ context.Context, route spec.Route, _ spec.Note, _ []spec.Button) (spec.Delivery, error) {
	s.calls++
	return spec.Delivery{Route: route, ID: "n1"}, s.err
}

// The wrapped notify adapter returns what the unwrapped one returns for
// every method, and appends one edge event per Send, a failed one with its
// reason code. An empty channel makes no call and leaves no event (ruling
// 84), and its ErrNoRoute is returned unchanged.
//
// What it costs when this fails: a notice goes out that the edges do not
// show, or the edges show a call an empty channel never made.
func TestWrapNotify(t *testing.T) {
	freshLinks(t)
	topic := []spec.Route{{Kind: "topic", Addr: "https://ntfy.example.com/acme?auth=x"}}
	note := spec.Note{Title: "hub", Body: "builder-2 waits"}
	boom := errors.New("ntfy: 503")
	for _, c := range []struct {
		name   string
		routes []spec.Route
		err    error
		events int
		want   spec.Outcome
		reason string
	}{
		{name: "sent", routes: topic, events: 1, want: spec.OutcomeOK},
		{name: "failed", routes: topic, err: boom, events: 1, want: spec.OutcomeFailed, reason: ReasonError},
		{name: "empty channel", routes: []spec.Route{{Kind: "topic"}}, err: spec.ErrNoRoute, events: 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			inner := &stubNotifier{routes: c.routes, err: c.err}
			var got []event.Event
			rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
			w, err := WrapNotify(inner, rec)
			if err != nil {
				t.Fatal(err)
			}
			if w.Name() != "stub" || !reflect.DeepEqual(w.Routes(), c.routes) {
				t.Errorf("Name %q Routes %v changed", w.Name(), w.Routes())
			}
			want, wantErr := inner.Send(context.Background(), spec.Route{}, note, nil)
			d, err := w.Send(context.Background(), spec.Route{}, note, nil)
			if d != want || err != wantErr { //nolint:errorlint // the very error
				t.Fatalf("Send returned %+v %v, want the adapter's %+v %v", d, err, want, wantErr)
			}
			if inner.calls != 2 {
				t.Errorf("the adapter was called %d times, want 2", inner.calls)
			}
			if len(got) != c.events {
				t.Fatalf("%d events, want %d", len(got), c.events)
			}
			if c.events == 0 {
				return
			}
			e := edgeOf(t, got[0])
			if got[0].Kind != "skein.edge.notify.send" || e.Outcome != c.want || e.Reason != c.reason ||
				e.Target != "ntfy.example.com" || e.BytesOut == nil || *e.BytesOut != int64(len(note.Body)) {
				t.Errorf("event %q %+v", got[0].Kind, e)
			}
		})
	}
	if l := Linked(); len(l) != 1 || l[0].Adapter != NotifyAdapter {
		t.Errorf("linked %+v, want notify once", l)
	}
}
