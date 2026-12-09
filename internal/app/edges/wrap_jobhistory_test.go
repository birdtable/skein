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

// What it costs when this fails: a job's run is not carried to the Engine,
// or its failure is lost.
func TestTheJobHistoryWrapperCarriesEachCall(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	events := 0
	rec := &Recorder{Project: "acme", Append: func(spool.Event) error { events++; return nil }}
	ctx := context.Background()
	inner := &contract.Kept{}
	h, err := WrapJobHistory(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1, 0).UTC()
	if err := h.KeepJobRun(ctx, spec.JobRun{Machine: "box", Job: "check", QueuedAt: at, StartedAt: at}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got, err := h.JobRuns(ctx, spec.JobRunsAsk{Machine: "box"}); err != nil || len(got) != 1 {
		t.Errorf("runs %+v, %v", got, err)
	}
	if events != 2 {
		t.Errorf("%d events, want one a call", events)
	}
	inner.Down = spec.ErrEngineDown
	if _, err := h.JobRuns(ctx, spec.JobRunsAsk{Machine: "box"}); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("got %v", err)
	}
}
