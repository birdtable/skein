package edges

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
)

type stubUsage struct{ err error }

func (s stubUsage) Usage(context.Context, spec.UsageAsk) (spec.FleetUsage, error) {
	return spec.FleetUsage{Agents: []spec.AgentTokens{{Agent: "hub", Week: 7}}}, s.err
}

// The wrapped read of a fleet's tokens returns what the bare one returns and
// appends one edge event, its target the fleet asked.
//
// What it costs when this fails: a read of the engine the edges do not show,
// or a result changed on the way back.
func TestWrapEngineUsage(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	inner := stubUsage{err: spec.ErrEngineDown}
	var got []spool.Event
	rec := &Recorder{Project: "acme", Append: func(e spool.Event) error { got = append(got, e); return nil }}
	w, err := WrapEngineUsage(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	rows, werr := w.Usage(context.Background(), spec.UsageAsk{Project: "acme"})
	want, ierr := inner.Usage(context.Background(), spec.UsageAsk{})
	if !reflect.DeepEqual(rows, want) || !errors.Is(werr, ierr) {
		t.Errorf("returned %+v %v, want %+v %v", rows, werr, want, ierr)
	}
	if len(got) != 1 || got[0].Kind != "skein.edge.engineclient.usage" {
		t.Fatalf("events %+v", got)
	}
	if e := edgeOf(t, got[0]); e.Outcome != spec.OutcomeFailed || e.Target != "acme" {
		t.Errorf("edge %+v", e)
	}
}
