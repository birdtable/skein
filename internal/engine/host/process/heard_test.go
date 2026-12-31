package process

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// keepingDB is a fleet's database that holds what it read, as the client of
// skein-database does: it says each table it was told moved and each reopen,
// to said, which the stream says its moves to as well.
type keepingDB struct {
	needDB
	said *[]string
}

func (d *keepingDB) Reopen() { *d.said = append(*d.said, "reopened") }

func (d *keepingDB) Moved(moved []spec.Moved) {
	for _, m := range moved {
		*d.said = append(*d.said, "dropped "+m.Table)
	}
}

func (d *keepingDB) PutBinding(context.Context, spec.Binding) error            { return nil }
func (d *keepingDB) MoveBinding(context.Context, string, string, string) error { return nil }

// tellsMoves says the project of each move it is told.
type tellsMoves struct {
	noStream
	said *[]string
}

func (s tellsMoves) Moved(project string, _ []spec.Moved) {
	*s.said = append(*s.said, "told of "+project)
}

type keepingFleet struct {
	*opened
	db *keepingDB
}

func (c keepingFleet) Has(string) (bool, error) { return true, nil }

func (c keepingFleet) Fleet(context.Context, string) (FleetDatabase, error) { return c.db, nil }

// keepingFleets is a keeper whose fleet acme is open, and what its database
// and the Engine's stream were told since.
func keepingFleets(t *testing.T) (*Fleets, *[]string) {
	t.Helper()
	said := &[]string{}
	db := &keepingDB{said: said}
	db.closer = closer{o: &opened{}, name: "acme"}
	f := NewFleets(time.Now)
	f.stream = tellsMoves{said: said}
	f.Opens(t.Context(), keepingFleet{opened: &opened{}, db: db})
	if _, err := f.Ledger(t.Context(), "acme", true); err != nil {
		t.Fatal(err)
	}
	<-f.timed // told as the database opened
	return f, said
}

// A commit's move reaches the fleet's database, which drops what it held of
// the table, before a reader of the Engine's stream is told; one of a fleet
// that is not open reaches the stream alone.
//
// What it costs when this fails: a session told that its agents moved reads
// them as they were before.
func TestAMoveDropsWhatIsHeldBeforeAReaderIsTold(t *testing.T) {
	t.Parallel()
	f, said := keepingFleets(t)
	f.heard(spec.Moved{Project: "acme", Table: spec.MovedAgentShown})
	f.heard(spec.Moved{Project: "tidy", Table: spec.MovedAgentShown})
	if want := []string{"dropped agent_shown", "told of acme", "told of tidy"}; !slices.Equal(*said, want) {
		t.Errorf("a move of acme and one of tidy, which is closed: %v, want %v", *said, want)
	}
}

// Where all of a fleet is to be read again, as its stream opens or after a
// restore, its database is reopened, which drops all it held, its clock wakes,
// and a reader of the engine's stream is told; the machine's has its settings
// rows checked at once and its list read.
//
// What it costs when this fails: a tool call is judged by a binding of the
// database a restore has just replaced.
func TestADatabaseToBeReadAgainIsHeldNoLonger(t *testing.T) {
	t.Parallel()
	for _, what := range []string{"", spec.MovedReplaced} {
		f, said := keepingFleets(t)
		f.heard(spec.Moved{Project: "acme", What: what})
		if want := []string{"reopened", "told of acme"}; !slices.Equal(*said, want) || len(f.timed) != 1 {
			t.Errorf("%q: %v, and the clock was told %d times; want %v and once", what, *said, len(f.timed), want)
		}
		*said = nil
		f.heard(spec.Moved{What: what})
		if len(f.resettle) != 1 || len(f.listed) != 1 || len(*said) != 0 {
			t.Errorf("%q: after the machine's: %d rounds of the settings, %d readings of the list, and %v", what, len(f.resettle), len(f.listed), *said)
		}
	}
}
