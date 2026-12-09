package edges

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

type stubLastHooks struct {
	spec.EngineReads
	err error
}

func (s stubLastHooks) LastHooks(context.Context, spec.LastHooksAsk) ([]spec.LastHook, error) {
	return []spec.LastHook{{Session: "s1"}}, s.err
}

// The wrapped read of the last hook events returns what the bare one returns
// and appends one edge event, its target the fleet asked.
//
// What it costs when this fails: a read of the engine the edges do not show,
// or a result changed on the way back.
func TestWrapEngineReadsLastHooks(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	inner := stubLastHooks{err: spec.ErrEngineDown}
	var got []event.Event
	rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
	w, err := WrapEngineReads(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	rows, werr := w.LastHooks(context.Background(), spec.LastHooksAsk{Project: "acme"})
	want, ierr := inner.LastHooks(context.Background(), spec.LastHooksAsk{})
	if !reflect.DeepEqual(rows, want) || !errors.Is(werr, ierr) {
		t.Errorf("returned %+v %v, want %+v %v", rows, werr, want, ierr)
	}
	if len(got) != 1 || got[0].Kind != "skein.edge.engineclient.last-hooks" {
		t.Fatalf("events %+v", got)
	}
	if e := edgeOf(t, got[0]); e.Outcome != spec.OutcomeFailed || e.Target != "acme" {
		t.Errorf("edge %+v", e)
	}
}
