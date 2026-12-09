package edges

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/launchfake"
)

// Each wrapped call returns what the bare one returns, and appends one edge
// event, named for it.
//
// What it costs when this fails: a start's launch kept or read that the
// edges do not show, or a wrapped read that answers another session.
func TestWrapLaunchRows(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	inner := &launchfake.Launches{}
	var got []string
	rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e.Kind); return nil }}
	w, err := WrapLaunchRows(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	ctx, at := t.Context(), time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	l := spec.Launch{Project: "acme", Agent: "builder-2", Session: "s-1", At: at}
	in := spec.Instance{Project: "acme", Name: "builder-1a2b", Kind: "builder", At: at}
	if err := w.PutLaunch(ctx, l); err != nil {
		t.Fatal(err)
	}
	if err := w.PutInstance(ctx, in); err != nil {
		t.Fatal(err)
	}
	if g, ok, err := w.Launch(ctx, "acme", "builder-2"); err != nil || !ok || g != l {
		t.Errorf("Launch: %+v %v %v, want %+v", g, ok, err, l)
	}
	if g, ok, err := w.Instance(ctx, "acme", "builder-ffff"); err != nil || ok {
		t.Errorf("an instance never run: %+v %v %v, want none", g, ok, err)
	}
	want := []string{"launch-put", "instance-put", "launch-read", "instance-read"}
	if len(got) != len(want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	for i, k := range want {
		if got[i] != "skein.edge.engineclient."+k {
			t.Errorf("event %d is %s, want %s", i, got[i], k)
		}
	}
}
