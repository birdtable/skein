package process

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// countedDB is a fleet's database that counts what it is asked, and says each
// write it confirmed.
type countedDB struct {
	needDB
	mu    sync.Mutex
	asked map[string]int
	wrote func(string)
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

func (d *countedDB) Confirmed(tell func(string)) { d.wrote = tell }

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
// next reads it again and sees what was written, whether the engine's own write
// was confirmed or the stream told of it; a database closed is read afresh.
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
	db.wrote("MoveBinding")
	if got := session(); got != "s-2" {
		t.Errorf("right after the write the binding is %q, want s-2", got)
	}
	f.heard(spec.Moved{Project: "acme", Table: spec.MovedAgentStates})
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
	f.heard(spec.Moved{Project: "acme", Table: spec.MovedAgentStates})
	db.wrote("PutEvent")
	ask("a second, other tables moved", 1, 1)
	db.shown = append(db.shown, spec.AgentShown{Agent: "builder-2"})
	f.heard(spec.Moved{Project: "acme", Table: spec.MovedAgentShown, Agent: "builder-2"})
	ask("after a row was written", 2, 2)
	ask("and again", 2, 2)
}

// Where all of a fleet is to be read again, as its stream opens or after a
// restore, all the engine holds of it goes, its clock wakes, and a reader of
// the engine's stream is told; the machine's has its settings rows checked at
// once and its list read.
//
// What it costs when this fails: a tool call is judged by a binding of the
// database a restore has just replaced.
func TestADatabaseToBeReadAgainIsHeldNoLonger(t *testing.T) {
	t.Parallel()
	for _, what := range []string{"", spec.MovedReplaced} {
		db := &countedDB{asked: map[string]int{}, shown: []spec.AgentShown{{Agent: "hub"}}}
		db.closer = closer{o: &opened{}, name: "acme"}
		db.bindings = []spec.Binding{{Project: "acme", Agent: "hub", SessionID: "s-1"}}
		f := NewFleets(time.Now)
		f.Opens(t.Context(), counted{opened: &opened{}, db: db})
		told := &tellsMoves{}
		f.stream = told
		read := func() {
			t.Helper()
			rows, err := f.Ledger(t.Context(), "acme", true)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.ShownOf(t.Context(), rows, "acme"); err != nil {
				t.Fatal(err)
			}
			if _, err := f.bindingsFor("acme", db).Binding(t.Context(), "acme", "hub"); err != nil {
				t.Fatal(err)
			}
		}
		read()
		<-f.timed // told as the database opened
		f.heard(spec.Moved{Project: "acme", What: what})
		read()
		if b, s := db.times("bindings"), db.times("shown"); b != 2 || s != 2 {
			t.Errorf("%q: the bindings were read %d times and the agents shown %d, want 2 of each", what, b, s)
		}
		if len(f.timed) != 1 || !slices.Equal(told.projects, []string{"acme"}) {
			t.Errorf("%q: the clock was told %d times and the stream %v, want once and acme", what, len(f.timed), told.projects)
		}
		f.heard(spec.Moved{What: what})
		if len(f.resettle) != 1 || len(f.listed) != 1 || len(told.projects) != 1 {
			t.Errorf("%q: after the machine's: %d rounds of the settings, %d readings of the list, the stream told %v", what, len(f.resettle), len(f.listed), told.projects)
		}
	}
}

// tellsMoves keeps the project of each move it is told.
type tellsMoves struct {
	noStream
	projects []string
}

func (s *tellsMoves) Moved(project string, _ []spec.Moved) { s.projects = append(s.projects, project) }
