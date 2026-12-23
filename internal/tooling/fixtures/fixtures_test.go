package fixtures

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// acme loads whole through today's formation.Load and
// rostertree.Load: its four agents, two teams, both phases, its run logs, its
// four kinds, web-builder's own file and the machine. tidy loads through
// formation.Load. A file of the set that stops loading fails here, with
// the loader's own words, before a test that reads it does.
//
// What it costs when this fails: the packages that move read a fixture
// set that no longer loads, and each move's tests fail for the set, not
// for the move.
func TestEveryFixtureLoads(t *testing.T) {
	f, err := formation.Load(paths.Dirs{}, Roster("acme"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(f.Teams) != 2 || len(f.Phases) != 2 || len(f.RunLogs()) == 0 {
		t.Errorf("acme: %d teams, %d phases, %d run logs, want 2, 2 and some", len(f.Teams), len(f.Phases), len(f.RunLogs()))
	}
	tr, err := rostertree.Load(rostertree.Paths{Roster: Roster("acme"), Machine: Machine()})
	if err != nil {
		t.Fatal(err)
	}
	if got := tr.Agents(); !slices.Equal(got, []string{"hub", "shop-lead", "builder-2", "web-builder"}) {
		t.Errorf("acme's agents: %v", got)
	}
	// its four kinds' files, with the starter kinds skein carries
	if got := tr.Kinds(); !slices.Equal(got, []string{"builder", "e2e", "lead", "orchestrator", "reviewer"}) {
		t.Errorf("acme's kinds: %v", got)
	}
	for _, k := range []string{"builder", "lead", "orchestrator", "reviewer"} {
		if !tr.HasKindFile(k) {
			t.Errorf("acme's kind %s has no file of its own", k)
		}
	}
	for _, name := range tr.Agents() {
		if _, err := tr.Resolve(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if w := slices.DeleteFunc(tr.Warnings(), func(w roster.Warning) bool { return w.Inert }); len(w) != 0 { // an inert key is named until its release
		t.Errorf("acme warns: %+v", w)
	}
	tidy, err := formation.Load(paths.Dirs{}, Roster("tidy"))
	if err != nil {
		t.Fatal(err)
	}
	if err := tidy.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(tidy.Agents) != 2 {
		t.Errorf("tidy: %d agents, want 2", len(tidy.Agents))
	}
}
