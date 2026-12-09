package engineclient

// skein job's runs, sent to the socket: spec.JobHistory, each call one
// request.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.JobHistory = Client{}

// KeepJobRun is spec.JobHistory's, as the machine database's one writer
// commits it.
func (c Client) KeepJobRun(ctx context.Context, r spec.JobRun, before time.Time) error {
	return c.write(ctx, spec.EngineKeepJobRunPath, spec.EngineKeepJobRun{Contract: spec.ContractVersion, Run: r, Before: before})
}

// JobRuns is spec.JobHistory's: the runs ask names, the oldest first, as
// the engine has committed them.
func (c Client) JobRuns(ctx context.Context, ask spec.JobRunsAsk) ([]spec.JobRun, error) {
	var got spec.EngineJobRuns
	err := c.ask(ctx, spec.EngineJobRunsPath, spec.EngineJobRunsAsk{Contract: spec.ContractVersion, Ask: ask}, &got)
	if err == nil {
		err = contract(got.Contract)
	}
	if err != nil {
		return nil, err
	}
	return got.Runs, nil
}
