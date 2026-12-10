package edges

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubLook is an EngineLook that answers what the test sets.
type stubLook struct{ err error }

func (s stubLook) OwnRun(context.Context) (spec.EngineOwnRun, error) {
	return spec.EngineOwnRun{StartedBy: spec.EngineStartedByHand}, s.err
}

func (s stubLook) Keeping(context.Context) ([]spec.Keeping, error) {
	return []spec.Keeping{{Fleet: "acme", State: spec.KeepingKept}}, s.err
}

func (s stubLook) Jobs(context.Context) (spec.EngineJobs, error) {
	return spec.EngineJobs{Jobs: []spec.JobState{{Name: "writer"}}}, s.err
}

// The wrapped reads return what the bare ones return, and append one edge
// event per request.
//
// What it costs when this fails: a read of the Engine's state the edges do
// not show.
func TestWrapEngineLook(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	inner := stubLook{err: spec.ErrEngineDown}
	var got []event.Event
	rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
	w, err := WrapEngineLook(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	wr, werr := w.OwnRun(t.Context())
	ir, _ := inner.OwnRun(t.Context())
	wk, kerr := w.Keeping(t.Context())
	ik, _ := inner.Keeping(t.Context())
	wj, jerr := w.Jobs(t.Context())
	ij, _ := inner.Jobs(t.Context())
	if !reflect.DeepEqual(wr, ir) || !reflect.DeepEqual(wk, ik) || !reflect.DeepEqual(wj, ij) || !errors.Is(jerr, spec.ErrEngineDown) || !errors.Is(werr, spec.ErrEngineDown) || !errors.Is(kerr, spec.ErrEngineDown) {
		t.Fatal("a request returned another result than the client's")
	}
	if len(got) != 3 || got[0].Kind != "skein.edge.engineclient.own-run" || got[1].Kind != "skein.edge.engineclient.keeping" || got[2].Kind != "skein.edge.engineclient.jobs" {
		t.Errorf("events %+v, want own-run, keeping and jobs", got)
	}
}
