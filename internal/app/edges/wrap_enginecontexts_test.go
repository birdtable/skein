package edges

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

type stubContexts struct {
	spec.EngineReads
	err error
}

func (s stubContexts) Contexts(context.Context, spec.ContextsAsk) ([]spec.ContextReading, error) {
	return []spec.ContextReading{{Agent: "hub"}}, s.err
}

// The wrapped read of the agents' contexts returns what the bare one returns
// and appends one edge event, its target the fleet asked.
//
// What it costs when this fails: a read of the engine the edges do not show,
// or a result changed on the way back.
func TestWrapEngineReadsContexts(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	inner := stubContexts{err: spec.ErrEngineDown}
	var got []event.Event
	rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
	w, err := WrapEngineReads(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	rows, werr := w.Contexts(context.Background(), spec.ContextsAsk{Project: "acme"})
	want, ierr := inner.Contexts(context.Background(), spec.ContextsAsk{})
	if !reflect.DeepEqual(rows, want) || !errors.Is(werr, ierr) {
		t.Errorf("returned %+v %v, want %+v %v", rows, werr, want, ierr)
	}
	if len(got) != 1 || got[0].Kind != "skein.edge.engineclient.contexts" {
		t.Fatalf("events %+v", got)
	}
	if e := edgeOf(t, got[0]); e.Outcome != spec.OutcomeFailed || e.Target != "acme" {
		t.Errorf("edge %+v", e)
	}
}
