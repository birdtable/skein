package edges

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// What it costs when this fails: a start of skein-database is not carried to
// it, or a person is told it runs when it does not.
func TestTheDatabaseStartWrapperCarriesEachStart(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	events := 0
	rec := &Recorder{Project: "acme", Append: func(event.Event) error { events++; return nil }}
	var got []string
	fails := spec.ErrDatabaseDown
	start, err := WrapDatabaseStart(func(_ context.Context, state, program string) error {
		got = append(got, state, program)
		return fails
	}, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	if err := start(t.Context(), "state", "skein-database"); !errors.Is(err, fails) {
		t.Errorf("a failed start says %v, want %v", err, fails)
	}
	if events != 1 || len(got) != 2 || got[0] != "state" || got[1] != "skein-database" {
		t.Errorf("%d events and %q, want one start of skein-database in state", events, got)
	}
}
