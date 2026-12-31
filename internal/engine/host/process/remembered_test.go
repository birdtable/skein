package process

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// countedDB is a fleet's database that counts what it is asked, and tells
// its commits.
type countedDB struct {
	needDB
	mu    sync.Mutex
	asked map[string]int
	tell  func([]spec.Moved)
	shown []spec.AgentShown
}

func (d *countedDB) count(what string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asked[what]++
}

func (d *countedDB) times(what string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.asked[what]
}

func (d *countedDB) Announce(tell func([]spec.Moved)) { d.tell = tell }

func (d *countedDB) Bindings(context.Context, string) ([]spec.Binding, error) {
	d.count("bindings")
	return slices.Clone(d.bindings), nil
}

func (d *countedDB) AgentStates(context.Context, string) ([]spec.AgentState, error) {
	d.count("agents")
	return slices.Clone(d.agents), nil
}

func (d *countedDB) AgentsShown(context.Context, string) ([]spec.AgentShown, error) {
	d.count("shown")
	return slices.Clone(d.shown), nil
}

func (d *countedDB) Binding(context.Context, string, string) (spec.Binding, error) {
	d.count("one")
	return d.bindings[0], nil
}

func (d *countedDB) PutBinding(context.Context, spec.Binding) error            { return nil }
func (d *countedDB) MoveBinding(context.Context, string, string, string) error { return nil }

type counted struct {
	*opened
	db *countedDB
}

func (c counted) Has(string) (bool, error) { return true, nil }

func (c counted) Fleet(context.Context, string) (FleetDatabase, error) { return c.db, nil }

// Rounds and decisions over a fleet no commit has moved ask its database for
// its bindings and its agents' rows once; after a commit that moves one, the
// next reads it again and sees what was written; a database closed, as a
// restore closes it, is read afresh.
//
// What it costs when this fails: every decision is a question to the
// database, or one is made on a binding that has since been written over.
func TestBindingsAndAgentRowsAreReadFromTheDatabaseOnlyOnceMoved(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC)
	o := &opened{}
	db := &countedDB{asked: map[string]int{}}
	db.closer = closer{o: o, name: "acme"}
	db.bindings = []spec.Binding{{Project: "acme", Agent: "hub", SessionID: "s-1", At: at}}
	f := NewFleets(func() time.Time { return at })
	f.host = "box"
	f.Opens(t.Context(), counted{opened: o, db: db})

	round := func() {
		t.Helper()
		if _, err := f.fleetNeeds(t.Context(), "acme", true, func(int, string) spec.Tri { return spec.No }); err != nil {
			t.Fatal(err)
		}
	}
	session := func() string {
		t.Helper()
		b, err := f.bindingsFor("acme", db).Binding(t.Context(), "acme", "hub")
		if err != nil {
			t.Fatal(err)
		}
		return b.SessionID
	}
	round()
	round()
	if got := session(); got != "s-1" {
		t.Errorf("the binding is %q, want s-1", got)
	}
	if b, a, one := db.times("bindings"), db.times("agents"), db.times("one"); b != 1 || a != 1 || one != 0 {
		t.Errorf("over an unmoved fleet: %d reads of bindings, %d of agents, %d of one binding; want 1, 1, 0", b, a, one)
	}

	db.bindings[0].SessionID = "s-2"
	db.tell([]spec.Moved{{Table: spec.MovedBindings}})
	if got := session(); got != "s-2" {
		t.Errorf("right after the write the binding is %q, want s-2", got)
	}
	db.tell([]spec.Moved{{Table: spec.MovedAgentStates}})
	round()
	if a := db.times("agents"); a != 2 {
		t.Errorf("after the agents moved: %d reads of them, want 2", a)
	}

	f.mu.Lock()
	err := f.shut("acme")
	f.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	before := db.times("bindings")
	round()
	if b := db.times("bindings"); b != before+1 {
		t.Errorf("after a close: %d reads of bindings, want %d", b, before+1)
	}
}

// What a screen shows of a fleet's agents is read from its database at the
// first ask after a commit moved it, and from memory at every other: a commit
// of another table leaves it held.
//
// What it costs when this fails: each open screen is a question to the
// database, or shows an agent as it was before its last turn.
func TestWhatAScreenShowsIsReadFromTheDatabaseOnlyOnceMoved(t *testing.T) {
	t.Parallel()
	o := &opened{}
	db := &countedDB{asked: map[string]int{}, shown: []spec.AgentShown{{Agent: "hub"}}}
	db.closer = closer{o: o, name: "acme"}
	f := NewFleets(time.Now)
	f.host = "box"
	f.Opens(t.Context(), counted{opened: o, db: db})
	ask := func(what string, agents, reads int) {
		t.Helper()
		rows, err := f.Ledger(t.Context(), "acme", true)
		if err != nil {
			t.Fatal(err)
		}
		got, err := f.ShownOf(t.Context(), rows, "acme")
		if err != nil || len(got) != agents || db.times("shown") != reads {
			t.Errorf("%s: %d agents (%v) and %d reads so far, want %d and %d", what, len(got), err, db.times("shown"), agents, reads)
		}
	}
	ask("a first screen", 1, 1)
	db.tell([]spec.Moved{{Table: spec.MovedAgentStates}, {Table: spec.MovedBindings}})
	ask("a second, other tables moved", 1, 1)
	db.shown = append(db.shown, spec.AgentShown{Agent: "builder-2"})
	db.tell([]spec.Moved{{Table: spec.MovedAgentShown, Agent: "builder-2"}})
	ask("after a row was written", 2, 2)
	ask("and again", 2, 2)
}
