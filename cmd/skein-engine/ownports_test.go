package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The Engine's own state folder's bindings are read from its databases, with
// no socket to ask: the fleet's unsent events are taken in first, as at the
// door, and a fleet with no database has no binding and gets no database.
//
// What it costs when this fails: a loop asks its own Engine over its socket,
// which keeps no data once its read routes are gone.
func TestTheEnginesOwnBindingsNeedNoSocket(t *testing.T) { //nolint:paralleltest // serial: it sets the process's wiring
	state := isolate.TempDir(t) // no socket recorded here, so a call over it fails
	var taken []string
	rows := &ownRows{}
	rows.hand(func(_ context.Context, fleet string, write bool) (door.Rows, error) {
		if write {
			t.Errorf("a read of %s asked to write", fleet)
		}
		return nil, nil
	})
	rows.handTakeIn(func(_ context.Context, fleet string) { taken = append(taken, fleet) })
	wirePorts(rows, state)

	if _, err := bound.Read(t.Context(), paths.Dirs{State: state}, "acme", "hub"); !errors.Is(err, bound.ErrNone) {
		t.Errorf("binding of a fleet with no database: %v, want none found", err)
	}
	if !slices.Equal(taken, []string{"acme"}) {
		t.Errorf("taken in: %v, want acme's before the read", taken)
	}
}
