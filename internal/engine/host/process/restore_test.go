package process

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/engine/host/door"
)

// restores is copies that restores by saying so, failing with err.
type restores struct {
	copies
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
		if _, err := f.Rows("acme"); err != nil {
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
