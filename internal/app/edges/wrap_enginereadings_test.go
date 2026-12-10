package edges

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

type fakeReadings struct {
	put spec.EngineReadingPut
	ans spec.EngineReading
}

func (f *fakeReadings) PutReading(_ context.Context, m spec.EngineReadingPut) error {
	f.put = m
	return nil
}

func (f *fakeReadings) Reading(context.Context, string) (spec.EngineReading, error) {
	return f.ans, nil
}

// The wrapped readings hand on the put as it was and return the answer as it
// was, a stale and a none reading still saying so, and add one edge event per
// call.
//
// What it costs when this fails: a reading the edges changed on its way, a
// stale one read as fresh or an unread field read as 0 (R5).
func TestWrapEngineReadings(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	var got []event.Event
	rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
	bare := &fakeReadings{ans: spec.EngineReading{Stale: true, Failed: "no list", Report: json.RawMessage(`{"unread":["list"]}`)}}
	w, err := WrapEngineReadings(bare, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	if err := w.PutReading(t.Context(), spec.EngineReadingPut{Project: "acme", Report: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if bare.put.Project != "acme" || string(bare.put.Report) != `{}` {
		t.Errorf("the put reached the Engine as %+v", bare.put)
	}
	r, err := w.Reading(t.Context(), "acme")
	if err != nil || !r.Stale || r.Failed != "no list" || string(r.Report) != `{"unread":["list"]}` {
		t.Errorf("reading %+v (%v), want the bare answer as it was", r, err)
	}
	if len(got) != 2 {
		t.Errorf("%d edge events, want one per call", len(got))
	}
}
