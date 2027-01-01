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
func (w jobHistoryEdge) JobRuns(ctx context.Context, ask spec.JobRunsAsk) ([]spec.JobRun, error) {
	return jobAnswer(ctx, w, "job-runs", ask.Machine, ask, w.h.JobRuns)
}

// JobPeaks is spec.JobHistory's JobPeaks, recorded.
func (w jobHistoryEdge) JobPeaks(ctx context.Context, ask spec.JobPeaksAsk) ([]spec.JobPeak, error) {
	return jobAnswer(ctx, w, "job-peaks", ask.Machine, ask, w.h.JobPeaks)
}

// jobAnswer is read's answer to ask, recorded as op on machine.
func jobAnswer[A, T any](ctx context.Context, w jobHistoryEdge, op, machine string, ask A, read func(context.Context, A) (T, error)) (got T, err error) {
	err = w.r.CallContext(ctx, w.adapter, op, machine, func() (Sent, error) {
		got, err = read(ctx, ask)
		return Sent{}, err
	})
	return got, err
}

// LastProof is spec.JobHistory's LastProof, recorded.
func (w jobHistoryEdge) LastProof(ctx context.Context, ask spec.JobProofAsk) (run spec.JobRun, ok bool, err error) {
	err = w.r.CallContext(ctx, w.adapter, "job-proof", ask.Machine, func() (Sent, error) {
		run, ok, err = w.h.LastProof(ctx, ask)
		return Sent{}, err
	})
	return run, ok, err
}
