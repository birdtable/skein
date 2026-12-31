package process

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/engine/host/door"
)

// restores is an Upkeep that restores by saying so, failing with err and
// answering kept.
type restores struct {
	Upkeep
	o    *opened
	kept string
	err  error
}

func (r restores) Restore(_ context.Context, name, _ string) (string, error) {
	r.o.say("restore " + name)
	return r.kept, r.err
}

// A restore is skein-database's to make: the engine closes nothing, keeps the
// fleet, and has reopened its database, which drops what was held of the one
// before, by the time its caller is answered. One that replaced nothing leaves
// what it held.
//
// What it costs when this fails: a person who restored a fleet is told it is
// done, and the next tool call is judged by a row of the database before.
func TestARestoreDropsWhatWasHeldBeforeItsCallerIsAnswered(t *testing.T) {
	t.Parallel()
	failed := errors.New("no room")
	for name, tc := range map[string]struct {
		restores
		reopened int
	}{
		"done":                         {restores{kept: "/kept/acme"}, 1},
		"done, with none before":       {restores{}, 1},
		"replaced, and it won't open":  {restores{kept: "/kept/acme", err: failed}, 1},
		"failed with nothing replaced": {restores{err: failed}, 0},
	} {
		o := &opened{}
		tc.o = o
		var said []string
		db := &keepingDB{said: &said}
		db.closer = closer{o: o, name: "acme"}
		f := backed(t, o, tc.restores, "acme")
		f.Opens(t.Context(), keepingFleet{opened: o, db: db})
		f.dbs["acme"] = db
		before := len(o.said())
		if kept, err := f.Restore(t.Context(), "acme", "/b/fleet-acme"); kept != tc.kept || !errors.Is(err, tc.err) {
			t.Errorf("%s: %q, %v", name, kept, err)
		}
		if got := o.said()[before:]; !slices.Equal(got, []string{"restore acme"}) {
			t.Errorf("%s: it did %v, want the restore alone", name, got)
		}
		if len(said) != tc.reopened {
			t.Errorf("%s: %v, want it reopened %d times", name, said, tc.reopened)
		}
		if got, err := f.Workers(); err != nil || len(got) != 1 {
			t.Errorf("%s: the fleets that have a worker: %v, %v", name, got, err)
		}
	}
}

// A fleet not owned is not restored, and a restore of the machine's database
// has its settings rows checked and the list of fleets read at once.
//
// What it costs when this fails: a fleet another engine owns is replaced under
// it, or the days a backup brought back delete what the files keep now.
func TestARestoreOfAFleetNotOwnedAndOfTheMachines(t *testing.T) {
	t.Parallel()
	o := &opened{}
	f := backed(t, o, restores{o: o}, "acme")
	before := len(o.said())
	if _, err := f.Restore(t.Context(), "tidy", "/b/fleet-tidy"); !errors.Is(err, door.ErrNotOwned) || len(o.said()) != before {
		t.Errorf("a fleet not owned: %v, and it did %v", err, o.said()[before:])
	}
	select {
	case <-f.listed: // owning acme told it
	default:
	}
	if _, err := f.Restore(t.Context(), "", "/b/machine"); err != nil {
		t.Fatal(err)
	}
	if len(f.resettle) != 1 || len(f.listed) != 1 {
		t.Errorf("after the machine's: %d rounds of the settings asked, %d readings of the list, want one of each", len(f.resettle), len(f.listed))
	}
}
