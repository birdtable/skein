package edges

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// What it costs when this fails: a read of the databases' sizes is not
// carried to the Engine, or its failure is lost.
func TestTheSizesWrapperCarriesEachRead(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	events := 0
	rec := &Recorder{Project: "acme", Append: func(spool.Event) error { events++; return nil }}
	ctx := context.Background()
	inner := &contract.Kept{}
	day := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	if err := inner.PutDatabaseSize(ctx, spec.DatabaseSize{Machine: "box", Database: "machine", Day: day, MeasuredAt: day, Bytes: 1}); err != nil {
		t.Fatal(err)
	}
	sizes, err := WrapDatabaseSizeReader(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := sizes.DatabaseSizes(ctx, "box", day); err != nil || len(got) != 1 {
		t.Errorf("read %+v, %v", got, err)
	}
	if events != 1 {
		t.Errorf("%d events, want one a read", events)
	}
	inner.Down = spec.ErrEngineDown
	if _, err := sizes.DatabaseSizes(ctx, "box", day); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("got %v", err)
	}
}
