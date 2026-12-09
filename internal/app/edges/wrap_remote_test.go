package edges

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubDoor is a Door that answers what the test sets.
type stubDoor struct{ err error }

func (s stubDoor) Launch(context.Context, spec.Command) (string, error) { return "h1", s.err }
func (s stubDoor) State(_ context.Context, h string) (spec.Observation, error) {
	return spec.Observation{Handle: h, State: "busy", At: time.Unix(5, 0).UTC()}, s.err
}
func (s stubDoor) Events(context.Context, string, string) ([]spec.Event, string, error) {
	return []spec.Event{{Kind: "Stop", Session: "s1"}}, "c2", s.err
}

// The wrapped remote adapter returns what the unwrapped one returns for
// every method, and appends one edge event per call, a failed call with
// its reason code, under the method's own op.
//
// What it costs when this fails: a call to another machine that the edges
// do not show, or a result the wrapper changed on the way back.
func TestWrapRemote(t *testing.T) {
	freshLinks(t)
	boom := errors.New("connection refused")
	for _, c := range []struct {
		name   string
		err    error
		want   spec.Outcome
		reason string
	}{
		{name: "ok", want: spec.OutcomeOK},
		{name: "failed", err: boom, want: spec.OutcomeFailed, reason: ReasonError},
	} {
		t.Run(c.name, func(t *testing.T) {
			inner := stubDoor{err: c.err}
			var got []event.Event
			rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
			w, err := WrapRemote(inner, rec, "https://box.example.com:8443/door")
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			wh, werr := w.Launch(ctx, spec.Command{})
			ih, ierr := inner.Launch(ctx, spec.Command{})
			wo, werr2 := w.State(ctx, "h1")
			io, ierr2 := inner.State(ctx, "h1")
			we, wn, werr3 := w.Events(ctx, "h1", "c1")
			ie, in, ierr3 := inner.Events(ctx, "h1", "c1")
			if wh != ih || !errors.Is(werr, ierr) || !reflect.DeepEqual(wo, io) || !errors.Is(werr2, ierr2) ||
				!reflect.DeepEqual(we, ie) || wn != in || !errors.Is(werr3, ierr3) {
				t.Fatalf("a method returned another result than the adapter's")
			}
			if len(got) != 3 {
				t.Fatalf("%d events, want 3", len(got))
			}
			for i, op := range []string{"launch", "state", "events"} {
				e := edgeOf(t, got[i])
				if got[i].Kind != "skein.edge.remote."+op || e.Outcome != c.want || e.Reason != c.reason || e.Target != "box.example.com" {
					t.Errorf("%s: event %q %+v", op, got[i].Kind, e)
				}
			}
		})
	}
	if l := Linked(); len(l) != 1 || l[0].Adapter != RemoteAdapter {
		t.Errorf("linked %+v, want remote once", l)
	}
}
