package process

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/engine/host/door"
)

// restores is an Upkeep that restores by saying so, failing with err.
type restores struct {
	Upkeep
	o   *opened
	err error
}

func (r restores) Restore(_ context.Context, name, _ string) (string, error) {
	r.o.say("restore " + name)
	if r.err != nil {
		return "", r.err
	}
	return "/kept/" + name, nil
}

// A restore has the database closed while the backup is put in its place, and
// open again after, whether or not that worked.
//
// What it costs when this fails: a database replaced under its writer, or a
// fleet the engine says it owns with no database behind it.
func TestARestoreClosesTheDatabaseAndOpensItAgain(t *testing.T) {
	t.Parallel()
	for _, failed := range []error{nil, errors.New("no room")} {
		o := &opened{}
		f := backed(t, o, restores{o: o, err: failed}, "acme")
		before := len(o.said())
		kept, err := f.Restore(t.Context(), "acme", "/b/fleet-acme")
		if !errors.Is(err, failed) || (failed == nil) != (kept == "/kept/acme") {
			t.Errorf("Restore with %v: %q, %v", failed, kept, err)
		}
		if got := o.said()[before:]; !slices.Equal(got, []string{"close acme", "restore acme", "open acme"}) {
			t.Errorf("Restore with %v did %v", failed, got)
		}
		if _, err := f.Rows(context.Background(), "acme"); err != nil {
			t.Errorf("after Restore with %v: %v", failed, err)
		}
	}
}

func TestARestoreOfAFleetNotOwnedOrNotOpeningAgain(t *testing.T) {
	t.Parallel()
	o := &opened{refuse: map[string]error{}}
	f := backed(t, o, restores{o: o}, "acme")
	if _, err := f.Restore(t.Context(), "tidy", "/b/fleet-tidy"); !errors.Is(err, door.ErrNotOwned) {
		t.Errorf("a fleet not owned: %v", err)
	}
	broken := errors.New("not a database")
	o.refuse["acme"] = broken
	if _, err := f.Restore(t.Context(), "acme", "/b/fleet-acme"); !errors.Is(err, broken) {
		t.Errorf("a database that does not open again: %v", err)
	}
	if got, err := f.Workers(); err != nil || len(got) != 0 {
		t.Errorf("still owned: %v, %v", got, err)
	}
}

// The machine's database is closed for its restore and open again after, and
// a send is counted by the one opened after.
//
// What it costs when this fails: a database replaced under its writer, or
// sends counted into a closed one.
func TestTheMachinesDatabaseIsClosedForItsRestore(t *testing.T) {
	t.Parallel()
	for _, failed := range []error{nil, errors.New("no room")} {
		o := &opened{}
		f := backed(t, o, restores{o: o, err: failed})
		f.openMachine = func() (MachineDatabase, error) { return o.Machine(t.Context()) }
		before := len(o.said())
		if _, err := f.Restore(t.Context(), "", "/b/machine"); !errors.Is(err, failed) {
			t.Errorf("Restore with %v: %v", failed, err)
		}
		if got := o.said()[before:]; !slices.Equal(got, []string{"close machine", "restore ", "open machine"}) {
			t.Errorf("Restore with %v did %v", failed, got)
		}
		if sends, err := f.Sends(); err != nil || sends == nil {
			t.Errorf("no send is counted after Restore with %v: %v", failed, err)
		}
	}
	o := &opened{}
	f := backed(t, o, restores{o: o})
	broken := errors.New("not a database")
	f.openMachine = func() (MachineDatabase, error) { return nil, broken }
	if _, err := f.Restore(t.Context(), "", "/b/machine"); !errors.Is(err, broken) {
		t.Errorf("a machine's database that does not open again: %v", err)
	}
	if _, err := f.Sends(); err == nil {
		t.Error("a send is counted with no database open")
	}
}
