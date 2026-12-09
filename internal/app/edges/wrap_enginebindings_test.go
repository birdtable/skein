package edges

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/bindingfake"
)

// Each wrapped call returns what the bare one returns, and appends one edge
// event, named for it.
//
// What it costs when this fails: a binding kept, read or moved that the
// edges do not show, or a wrapped read that answers another session.
func TestWrapBindingRows(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	inner := &bindingfake.Bindings{}
	var got []string
	rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e.Kind); return nil }}
	w, err := WrapBindingRows(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	b := spec.Binding{Schema: 2, Project: "acme", Agent: "builder-2", SessionID: "s-1", At: time.Date(2026, 12, 9, 6, 0, 0, 0, time.UTC)}
	if err := w.PutBinding(ctx, b); err != nil {
		t.Fatal(err)
	}
	if g, err := w.Binding(ctx, "acme", "builder-2"); err != nil || !reflect.DeepEqual(g, b) {
		t.Errorf("Binding: %+v %v, want %+v", g, err, b)
	}
	if err := w.MoveBinding(ctx, "acme", "builder-2", "builder-3"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Binding(ctx, "acme", "builder-2"); !errors.Is(err, spec.ErrNoBinding) {
		t.Errorf("the moved name still reads: %v", err)
	}
	want := []string{"binding-put", "binding-read", "binding-move", "binding-read"}
	if len(got) != len(want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	for i, k := range want {
		if got[i] != "skein.edge.engineclient."+k {
			t.Errorf("event %d is %s, want %s", i, got[i], k)
		}
	}
}
