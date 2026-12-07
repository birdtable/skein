package edges

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/heldfake"
)

// What it costs when this fails: a write the Host makes is not carried to
// the Engine, or its failure is lost.
func TestTheHeldStartsWrapperCarriesEachCall(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	events := 0
	rec := &Recorder{Project: "acme", Append: func(spool.Event) error { events++; return nil }}
	ctx := context.Background()
	inner := &heldfake.Queue{}
	q, err := WrapEngineHostQueue(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	row := spec.HostQueued{Project: "acme", Machine: "box", Agent: "hub", WaitsFor: spec.WaitsForPlace}
	if err := errors.Join(q.HoldStart(ctx, row), q.HoldQueued(ctx, "acme", "hub", "box")); err != nil {
		t.Fatal(err)
	}
	if got, err := q.HeldStarts(ctx, "acme", "box"); err != nil || len(got) != 1 || inner.Queue["hub"] != spec.QueueHeld {
		t.Errorf("held %+v, %v; queue %q", got, err, inner.Queue["hub"])
	}
	if err := errors.Join(q.DoneQueued(ctx, "acme", "hub"), q.DropStart(ctx, "acme", "box", "hub")); err != nil {
		t.Fatal(err)
	}
	if events != 5 {
		t.Errorf("%d events, want one a call", events)
	}
	inner.Down = spec.ErrEngineDown
	if _, err := q.HeldStarts(ctx, "acme", "box"); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("got %v", err)
	}
}
