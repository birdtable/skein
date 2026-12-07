package edges

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubExports is an EngineExports that answers what the test sets.
type stubExports struct{ err error }

func (s stubExports) Export(_ context.Context, fleet, name string) (spec.EngineExported, error) {
	return spec.EngineExported{Folder: "/" + fleet + "/" + name}, s.err
}

// The wrapped export returns what the bare one returns, and appends one
// edge event per request.
//
// What it costs when this fails: an export the edges do not show.
func TestWrapEngineExports(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	inner := stubExports{err: spec.ErrEngineDown}
	var got []spool.Event
	rec := &Recorder{Project: "acme", Append: func(e spool.Event) error { got = append(got, e); return nil }}
	w, err := WrapEngineExports(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	we, werr := w.Export(t.Context(), "acme", "first")
	ie, ierr := inner.Export(t.Context(), "acme", "first")
	if !reflect.DeepEqual(we, ie) || !errors.Is(werr, ierr) {
		t.Fatal("a request returned another result than the client's")
	}
	if len(got) != 1 || got[0].Kind != "skein.edge.engineclient.export" {
		t.Errorf("events %+v, want one export", got)
	}
}
