package edges

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubMessages is an EngineMessages that answers each message delivered,
// or with the test's error.
type stubMessages struct{ err error }

func (s stubMessages) Send(_ context.Context, m spec.HostMessage) (spec.HostMessage, error) {
	m.Session, m.Delivered = "s-1", time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	return m, s.err
}

// The wrapped send returns what the bare one returns, and appends one edge
// event per message, its target the receiver.
//
// What it costs when this fails: a message handed to the Engine that the
// edges do not show.
func TestWrapEngineMessages(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	for _, inner := range []stubMessages{{}, {err: spec.ErrEngineDown}} {
		var got []spool.Event
		rec := &Recorder{Project: "acme", Append: func(e spool.Event) error { got = append(got, e); return nil }}
		w, err := WrapEngineMessages(inner, rec, EngineDoorLink())
		if err != nil {
			t.Fatal(err)
		}
		m := spec.HostMessage{ID: "send-1", Project: "acme", From: "hub", To: "builder-2", Text: "take the next ticket"}
		wm, werr := w.Send(t.Context(), m)
		im, ierr := inner.Send(t.Context(), m)
		if !reflect.DeepEqual(wm, im) || !errors.Is(werr, ierr) {
			t.Errorf("%v: %+v %v, the client's %+v %v", inner.err, wm, werr, im, ierr)
		}
		if len(got) != 1 || got[0].Kind != "skein.edge.engineclient.message" {
			t.Errorf("%v: events %+v, want one message", inner.err, got)
		}
	}
}
