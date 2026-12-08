package edges

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubLogs is an EngineLogs that answers what the test sets.
type stubLogs struct{ err error }

func (s stubLogs) Log(context.Context) (spec.EngineLog, error) {
	return spec.EngineLog{Lines: []string{"listening"}}, s.err
}

// The wrapped read returns what the bare one returns, and appends one edge
// event per request.
//
// What it costs when this fails: a read of the log the edges do not show.
func TestWrapEngineLogs(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	inner := stubLogs{err: spec.ErrEngineDown}
	var got []event.Event
	rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
	w, err := WrapEngineLogs(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	we, werr := w.Log(t.Context())
	ie, ierr := inner.Log(t.Context())
	if !reflect.DeepEqual(we, ie) || !errors.Is(werr, ierr) {
		t.Fatal("a request returned another result than the client's")
	}
	if len(got) != 1 || got[0].Kind != "skein.edge.engineclient.log" {
		t.Errorf("events %+v, want one log", got)
	}
}
