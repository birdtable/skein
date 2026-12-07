package edges

import (
	"errors"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/spool"
	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/factfake"
)

// The wrapped facts' reads and writes return what the bare ones return,
// and append one edge event per request, its target the fleet.
//
// What it costs when this fails: the view's calls to the engine for its
// transcripts are calls the edges do not show.
func TestWrapFactRows(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	inner := &factfake.FactRows{}
	var got []spool.Event
	rec := &Recorder{Project: "acme", Append: func(e spool.Event) error { got = append(got, e); return nil }}
	w, err := WrapFactRows(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	id := transcriptfact.Named("", "/home/acme/.claude/projects/a/s.jsonl", 3, []byte("{}\n"))
	id.Machine = "box"
	round, perr := w.PutFacts(t.Context(), "acme", []spec.FactNote{{ID: id, Path: "s.jsonl", To: 3, State: []byte("x"), Format: 1}}, nil)
	if perr != nil || len(round.Written) != 1 {
		t.Fatalf("the put through the edge: %+v, %v", round, perr)
	}
	wh, wok, werr := w.FactsHeld(t.Context(), "acme", id, spec.FactRead{Format: 1})
	ih, iok, ierr := inner.FactsHeld(t.Context(), "acme", id, spec.FactRead{Format: 1})
	if !reflect.DeepEqual(wh, ih) || wok != iok || !errors.Is(werr, ierr) {
		t.Fatal("a read returned another result than the client's")
	}
	if len(got) != 2 || got[0].Kind != "skein.edge.engineclient.facts-put" || got[1].Kind != "skein.edge.engineclient.facts-held" {
		t.Errorf("events %+v, want a put and a read", got)
	}
}
