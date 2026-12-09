package edges

import (
	"context"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/fake"
)

// What it costs when this fails: a configuration sent to the Engine that
// the edges do not show.
func TestWrapGivenCopies(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	var got []event.Event
	rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
	w, err := WrapGivenCopies(&fake.Given{}, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := w.PutGiven(ctx, "acme", "box", spec.Given{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.LastGiven(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d events, want 2", len(got))
	}
	for i, op := range []string{"given-put", "given"} {
		if e := edgeOf(t, got[i]); got[i].Kind != "skein.edge.engineclient."+op || e.Outcome != spec.OutcomeOK || e.Target != "acme" {
			t.Errorf("%s: event %q %+v", op, got[i].Kind, e)
		}
	}
}
