package edges

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubRestores is an EngineRestores that fails as the test sets.
type stubRestores struct{ err error }

func (s stubRestores) Restore(_ context.Context, name, _ string) (string, error) {
	return "kept " + name, s.err
}

// The wrapped restore returns what the bare one returns, and appends one
// edge event.
//
// What it costs when this fails: a restore the edges do not show.
func TestWrapEngineRestores(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	var got []event.Event
	rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
	w, err := WrapEngineRestores(stubRestores{err: spec.ErrEngineDown}, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	kept, err := w.Restore(t.Context(), "acme", "/b/new")
	if kept != "kept acme" || !errors.Is(err, spec.ErrEngineDown) {
		t.Fatalf("another result than the client's: %q, %v", kept, err)
	}
	if len(got) != 1 || got[0].Kind != "skein.edge.engineclient.restore" {
		t.Errorf("events %+v, want one restore", got)
	}
}
