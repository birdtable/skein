package edges

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubReport is an EngineReport that answers what the test sets.
type stubReport struct{ err error }

func (s stubReport) Report(context.Context, spec.ReportAsk) ([]spec.ReportAgent, error) {
	return []spec.ReportAgent{{Agent: "hub", Input: 1}}, s.err
}

// The wrapped read returns what the bare one returns, and appends one edge
// event per request.
//
// What it costs when this fails: a read of the report's span the edges do
// not show.
func TestWrapEngineReport(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	inner := stubReport{err: spec.ErrEngineDown}
	var got []event.Event
	rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
	w, err := WrapEngineReport(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	q := spec.ReportAsk{Project: "acme"}
	wr, werr := w.Report(t.Context(), q)
	ir, ierr := inner.Report(t.Context(), q)
	if !reflect.DeepEqual(wr, ir) || !errors.Is(werr, ierr) {
		t.Fatal("a request returned another result than the client's")
	}
	if len(got) != 1 || got[0].Kind != "skein.edge.engineclient.report" {
		t.Errorf("events %+v, want one report", got)
	}
}
