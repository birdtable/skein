package edges

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubStream is an EngineStream that answers what the test sets.
type stubStream struct {
	ch  chan spec.Moved
	err error
}

func (s stubStream) Follow(context.Context, spec.StreamCursor) (<-chan spec.Moved, error) {
	return s.ch, s.err
}

// The wrapped stream hands back the client's channel and error, and appends
// one edge event per Follow, not one per Moved.
//
// What it costs when this fails: a watch's stream the edges do not show.
func TestWrapEngineStream(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	inner := stubStream{ch: make(chan spec.Moved, 1), err: spec.ErrEngineDown}
	inner.ch <- spec.Moved{Project: "acme"}
	var got []event.Event
	rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
	w, err := WrapEngineStream(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	ch, werr := w.Follow(t.Context(), spec.StreamCursor{})
	if ch != (<-chan spec.Moved)(inner.ch) || !errors.Is(werr, inner.err) {
		t.Fatal("a Follow returned another result than the client's")
	}
	<-ch
	if len(got) != 1 || got[0].Kind != "skein.edge.engineclient.stream" {
		t.Errorf("events %+v, want one stream", got)
	}
}
