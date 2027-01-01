package engineclient

// skein job's runs, sent to the socket: spec.JobHistory, each call one
// request.

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.JobHistory = Client{}

// KeepJobRun is spec.JobHistory's, as the machine database's one writer
// commits it.
func (c Client) KeepJobRun(ctx context.Context, r spec.JobRun, before time.Time) error {
	return c.write(ctx, spec.EngineKeepJobRunPath, spec.EngineKeepJobRun{Contract: spec.DoorVersion, Run: r, Before: before})
}

// JobRuns is spec.JobHistory's: the runs ask names, in their key's order,
// as the engine has committed them, every page of them up to ask's Limit.
func (c Client) JobRuns(ctx context.Context, ask spec.JobRunsAsk) ([]spec.JobRun, error) {
	out := []spec.JobRun{}
	limit, limited := ask.Limit, ask.Limit > 0
	for {
		if limited {
			ask.Limit = limit - len(out)
		}
		var got spec.EngineJobRuns
		err := c.ask(ctx, spec.EngineJobRunsPath, spec.EngineJobRunsAsk{Contract: spec.DoorVersion, Ask: ask}, &got)
		if err == nil {
			err = contract(got.Contract)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, got.Runs...)
		if !got.More || limited && len(out) >= limit {
			return out, nil
		}
		if len(got.Runs) == 0 {
			return nil, fmt.Errorf("skein-engine says more of %s's job runs follow an empty page", ask.Machine)
		}
		ask.After = new(got.Runs[len(got.Runs)-1].Key())
	}
}

// JobPeaks is spec.JobHistory's, one small answer however long the history.
func (c Client) JobPeaks(ctx context.Context, ask spec.JobPeaksAsk) ([]spec.JobPeak, error) {
	var got spec.EngineJobPeaks
	err := c.ask(ctx, spec.EngineJobPeaksPath, spec.EngineJobPeaksAsk{Contract: spec.DoorVersion, Ask: ask}, &got)
	if err == nil {
		err = contract(got.Contract)
	}
	if err != nil {
		return nil, err
	}
	return got.Peaks, nil
}

// LastProof is spec.JobHistory's, one run at most.
func (c Client) LastProof(ctx context.Context, ask spec.JobProofAsk) (spec.JobRun, bool, error) {
	var got spec.EngineJobProof
	err := c.ask(ctx, spec.EngineJobProofPath, spec.EngineJobProofAsk{Contract: spec.DoorVersion, Ask: ask}, &got)
	if err == nil {
		err = contract(got.Contract)
	}
	if err != nil || got.Run == nil {
		return spec.JobRun{}, false, err
	}
	return *got.Run, true, nil
}
