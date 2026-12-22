package cmd

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/plan"
)

// A round's ledger lines name skein, read back from the ledger: the held
// note its rule drops and the stand-down it asks, though the Engine's worker
// runs with no agent in its environment, where caller() is the operator. A
// person's command keeps the person.
//
// What it costs when this fails: the ledger says the operator dropped a
// note or stood an agent down when no person ran anything, and whoever reads
// it looks for a person who was never there.
func TestARoundsLedgerLinesNameSkein(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, keepsRoster)
	dryRun(t, false)
	if got := caller(); got != formation.Operator {
		t.Fatalf("caller() is %q, not the operator: the case reads nothing", got)
	}
	d := envDirs(t)
	if err := inbox.Post(t.Context(), d, "acme", "builder-1", inbox.Note{ID: "send-old", At: time.Now().Add(-72 * time.Hour), From: "hub", Text: "a ticket from three days ago"}); err != nil {
		t.Fatal(err)
	}
	round, code := openFleet(d, p.file)
	if round == nil {
		t.Fatal(code)
	}
	round.AsRound() // as watchFleet marks its crew
	if gone, _, err := round.SweepFor(t.Context(), "builder-1"); err != nil || gone != 1 {
		t.Fatalf("the sweep dropped %d, %v; want the three-day-old note", gone, err)
	}
	round.Stand.Log(t.Context(), "builder-1", loop.Requested, "asked by skein: idle", nil)
	person, code := openFleet(d, p.file)
	if person == nil {
		t.Fatal(code)
	}
	person.Stand.Log(t.Context(), "builder-2", loop.Requested, "asked by operator: stop builder-2", nil)
	ls, _, err := ledger.Read(d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"builder-1 " + ledger.Dropped: plan.BySkein, "builder-1 " + ledger.Requested: plan.BySkein, "builder-2 " + ledger.Requested: formation.Operator}
	for _, l := range ls {
		key := l.Agent + " " + l.Action
		if by, ok := want[key]; ok {
			if l.By != by {
				t.Errorf("%s is by %q, want %q: %+v", key, l.By, by, l)
			}
			delete(want, key)
		}
	}
	for key := range want {
		t.Errorf("the ledger holds no %s line: %+v", key, ls)
	}
}
