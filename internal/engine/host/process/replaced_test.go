package process

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// behindQueue is a fleet's database behind skein-database's client, closed
// once a restored copy has answered, until it is reopened.
type behindQueue struct {
	needDB
	closed bool
}

func (d *behindQueue) Reopen() { d.closed = false }

func (d *behindQueue) PutBinding(context.Context, spec.Binding) error            { return nil }
func (d *behindQueue) MoveBinding(context.Context, string, string, string) error { return nil }

func (d *behindQueue) Binding(context.Context, string, string) (spec.Binding, error) {
	if d.closed {
		return spec.Binding{}, spec.ErrDatabaseReplaced
	}
	return d.bindings[0], nil
}

// openTold is a stream that keeps what it is told, and whether it was told
// while db was closed.
type openTold struct {
	noStream
	db    *behindQueue
	moved []spec.Moved
	early bool
}

func (s *openTold) Moved(project string, moved []spec.Moved) {
	s.early = s.early || s.db.closed
	for _, m := range moved {
		m.Project = project
		s.moved = append(s.moved, m)
	}
}

// closedFleet hands out d.
type closedFleet struct {
	*opened
	db *behindQueue
}

func (c closedFleet) Has(string) (bool, error) { return true, nil }

func (c closedFleet) Fleet(context.Context, string) (FleetDatabase, error) { return c.db, nil }

// A fleet's database a restore replaced is reopened, at a "read again" as at
// the word that says replaced: the next decision reads the restored one, the
// fleet's timers are read again, and the Engine's followers are told once it
// is open.
//
// What it costs when this fails: an approval spent since the backup, or a
// session's binding, decides on in memory after the restore that took it back;
// or the fleet's worker never hears of the restore, and the transcripts the
// restored database lacks are not read into it again.
func TestAReplacedDatabaseIsReopenedBeforeItsFollowersAreTold(t *testing.T) {
	t.Parallel()
	for _, again := range []bool{false, true} {
		at := time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC)
		o := &opened{}
		db := &behindQueue{}
		db.closer = closer{o: o, name: "acme"}
		db.bindings = []spec.Binding{{Project: "acme", Agent: "hub", SessionID: "s-1", At: at}}
		f := NewFleets(func() time.Time { return at })
		told := &openTold{db: db}
		f.stream = told
		f.Opens(t.Context(), closedFleet{opened: o, db: db})
		f.mu.Lock()
		_, err := f.openOne("acme")
		f.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		session := func() string {
			t.Helper()
			b, err := f.bindingsFor("acme", db).Binding(t.Context(), "acme", "hub")
			if err != nil {
				t.Fatal(err)
			}
			return b.SessionID
		}
		if got := session(); got != "s-1" {
			t.Fatalf("the binding is %q, want s-1", got)
		}
		for len(f.timed) > 0 {
			<-f.timed
		}

		db.bindings[0].SessionID, db.closed = "s-0", true // yesterday's
		f.replaced("acme", again)
		if got := session(); got != "s-0" {
			t.Errorf("again %v: the binding is %q, want the restored s-0", again, got)
		}
		want := spec.Moved{Project: "acme", What: spec.MovedReplaced}
		if again {
			want.What = ""
		}
		if !slices.Equal(told.moved, []spec.Moved{want}) || told.early {
			t.Errorf("again %v: the followers heard %+v, before it was open %v; want %+v", again, told.moved, told.early, want)
		}
		if len(f.timed) != 1 {
			t.Errorf("again %v: the fleet's timers are not read again", again)
		}
	}
}

// The machine's database replaced has the list of fleets read and every
// database's upkeep settings written again.
//
// What it costs when this fails: after a restore the Engine runs the fleets,
// and skein-database the backups, of before it.
func TestTheMachinesDatabaseReplacedHasItsListAndSettingsReadAgain(t *testing.T) {
	t.Parallel()
	f := NewFleets(time.Now)
	f.replaced("", false)
	if len(f.listed) != 1 || len(f.resettle) != 1 {
		t.Errorf("the list was told %d times, the settings %d", len(f.listed), len(f.resettle))
	}
}
