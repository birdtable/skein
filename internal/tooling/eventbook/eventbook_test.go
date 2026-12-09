package eventbook

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An event kept under a state folder is read back filled, by its project
// and its time, oldest first, and never under another state folder.
//
// What it costs when this fails: a test reads events another test kept, or
// misses the one it kept, and passes or fails for the book's sake.
func TestABookReadsBackWhatItKept(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC)
	var b Book
	own, other := paths.Dirs{State: "/own"}, paths.Dirs{State: "/other"}
	for _, e := range []spec.SpoolEvent{
		{Project: "acme", Agent: "hub", Kind: spec.SpoolTurnStart, Src: "hook", TS: at.Add(time.Minute)},
		{Project: "acme", Agent: "builder-2", Kind: spec.SpoolTurnEnd, Src: "hook", TS: at},
		{Project: "tidy", Agent: "hub", Kind: spec.SpoolTurnStart, Src: "hook", TS: at},
	} {
		if err := b.Append(own, e); err != nil {
			t.Fatal(err)
		}
	}
	r, err := b.Source(own.State).Between("acme", at, at.Add(time.Hour))
	if err != nil || len(r.Events) != 2 || r.Events[0].Agent != "builder-2" || r.Events[0].ID == "" || r.Events[0].V == 0 {
		t.Fatalf("acme's events: %+v, %v; want builder-2's then hub's, filled", r.Events, err)
	}
	if r, _ := b.Source(own.State).Between("acme", at.Add(2*time.Minute), at.Add(time.Hour)); len(r.Events) != 0 {
		t.Errorf("events before the span: %+v", r.Events)
	}
	if r, _ := b.Source(other.State).Between("acme", at, at.Add(time.Hour)); len(r.Events) != 0 {
		t.Errorf("another state folder's events: %+v", r.Events)
	}
}
