package edges

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

type stubSchemas struct{ err error }

func (s stubSchemas) DatabaseSchemas(context.Context) ([]spec.HeldSchema, error) {
	if s.err != nil {
		return nil, s.err
	}
	return []spec.HeldSchema{{Database: "machine"}}, nil
}

// What it costs when this fails: a read of the databases' layouts is not
// carried to the Engine, or its failure is lost.
func TestTheSchemasWrapperCarriesEachRead(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	events := 0
	rec := &Recorder{Project: "acme", Append: func(event.Event) error { events++; return nil }}
	for _, fail := range []error{nil, spec.ErrEngineDown} {
		schemas, err := WrapDatabaseSchemasReader(stubSchemas{fail}, rec, EngineDoorLink())
		if err != nil {
			t.Fatal(err)
		}
		if got, err := schemas.DatabaseSchemas(context.Background()); !errors.Is(err, fail) || (fail == nil) != (len(got) == 1) {
			t.Errorf("read %+v, %v, want the inner's own", got, err)
		}
	}
	if events != 2 {
		t.Errorf("%d events, want one a read", events)
	}
}
