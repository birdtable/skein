package edges

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// What it costs when this fails: a job's run is not carried to the Engine,
// or its failure is lost.
func TestTheJobHistoryWrapperCarriesEachCall(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	events := 0
	rec := &Recorder{Project: "acme", Append: func(event.Event) error { events++; return nil }}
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
	if got, err := h.JobPeaks(ctx, spec.JobPeaksAsk{Machine: "box", Runs: 5}); err != nil || len(got) != 0 {
		t.Errorf("peaks %+v, %v", got, err)
	}
	proof := spec.JobProofAsk{Machine: "box", Tier: "full", Tree: "d94de7d"}
	if r, ok, err := h.LastProof(ctx, proof); err != nil || ok {
		t.Errorf("proof %+v %v, %v", r, ok, err)
	}
	if events != 4 {
		t.Errorf("%d events, want one a call", events)
	}
	inner.Down = spec.ErrEngineDown
	if _, err := h.JobRuns(ctx, spec.JobRunsAsk{Machine: "box"}); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("got %v", err)
	}
	if _, err := h.JobPeaks(ctx, spec.JobPeaksAsk{Machine: "box", Runs: 5}); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("peaks: %v", err)
	}
	if _, ok, err := h.LastProof(ctx, proof); ok || !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("proof: %v, %v", ok, err)
	}
}
