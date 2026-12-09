package door

// The calls on skein job's runs, which the machine's database keeps, so no
// fleet needs to be owned for them: a run kept, and the machine's read.

import (
	"context"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// jobRunsRoutes adds the job history's two calls to mux, reaching k's.
func jobRunsRoutes(mux *http.ServeMux, k Keeper) {
	inMachine(mux, k.JobHistory, spec.EngineKeepJobRunPath, func(m *spec.EngineKeepJobRun) *int { return &m.Contract },
		func(ctx context.Context, h spec.JobHistory, m *spec.EngineKeepJobRun) (any, error) {
			return spec.EngineDone{Contract: spec.ContractVersion}, h.KeepJobRun(ctx, m.Run, m.Before)
		})
	inMachine(mux, k.JobHistory, spec.EngineJobRunsPath, func(m *spec.EngineJobRunsAsk) *int { return &m.Contract },
		func(ctx context.Context, h spec.JobHistory, m *spec.EngineJobRunsAsk) (any, error) {
			runs, err := h.JobRuns(ctx, m.Ask)
			if runs == nil {
				runs = []spec.JobRun{}
			}
			return spec.EngineJobRuns{Contract: spec.ContractVersion, Runs: runs}, err
		})
}
