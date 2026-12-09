package edges

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapJobHistory returns a spec.JobHistory that calls h through r, one
// edge event per call, its target the machine.
func WrapJobHistory(h spec.JobHistory, r *Recorder, l Link) (spec.JobHistory, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return jobHistoryEdge{h: h, r: r, adapter: l.Adapter}, nil
}

type jobHistoryEdge struct {
	h       spec.JobHistory
	r       *Recorder
	adapter string
}

// KeepJobRun is spec.JobHistory's KeepJobRun, recorded.
func (w jobHistoryEdge) KeepJobRun(ctx context.Context, run spec.JobRun, before time.Time) error {
	return w.r.CallContext(ctx, w.adapter, "job-run-keep", run.Machine, func() (Sent, error) {
		return Sent{}, w.h.KeepJobRun(ctx, run, before)
	})
}

// JobRuns is spec.JobHistory's JobRuns, recorded.
func (w jobHistoryEdge) JobRuns(ctx context.Context, ask spec.JobRunsAsk) (runs []spec.JobRun, err error) {
	err = w.r.CallContext(ctx, w.adapter, "job-runs", ask.Machine, func() (Sent, error) {
		runs, err = w.h.JobRuns(ctx, ask)
		return Sent{}, err
	})
	return runs, err
}
