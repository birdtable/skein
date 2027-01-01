package door

// The calls on skein job's runs, which the machine's database keeps, so no
// fleet needs to be owned for them: a run kept, the machine's read, a page at
// a time, and the two small answers a run asks for as it starts.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// jobRunPageRows bounds the runs one page's read sorts out.
const jobRunPageRows = 2000

// jobRunsRoutes adds the job history's calls to mux, reaching k's.
func jobRunsRoutes(mux *http.ServeMux, k Keeper) {
	inMachine(mux, k.JobHistory, spec.EngineKeepJobRunPath, func(m *spec.EngineKeepJobRun) *int { return &m.Contract },
		func(ctx context.Context, h spec.JobHistory, m *spec.EngineKeepJobRun) (any, error) {
			return spec.EngineDone{Contract: spec.DoorVersion}, h.KeepJobRun(ctx, m.Run, m.Before)
		})
	inMachine(mux, k.JobHistory, spec.EngineJobRunsPath, func(m *spec.EngineJobRunsAsk) *int { return &m.Contract },
		func(ctx context.Context, h spec.JobHistory, m *spec.EngineJobRunsAsk) (any, error) {
			runs, more, err := jobRunPage(ctx, h, m.Ask)
			return spec.EngineJobRuns{Contract: spec.DoorVersion, Runs: runs, More: more}, err
		})
	inMachine(mux, k.JobHistory, spec.EngineJobPeaksPath, func(m *spec.EngineJobPeaksAsk) *int { return &m.Contract },
		func(ctx context.Context, h spec.JobHistory, m *spec.EngineJobPeaksAsk) (any, error) {
			out := spec.EngineJobPeaks{Contract: spec.DoorVersion}
			var err error
			out.Peaks, err = h.JobPeaks(ctx, m.Ask)
			return out, err
		})
	inMachine(mux, k.JobHistory, spec.EngineJobProofPath, func(m *spec.EngineJobProofAsk) *int { return &m.Contract },
		func(ctx context.Context, h spec.JobHistory, m *spec.EngineJobProofAsk) (any, error) {
			out := spec.EngineJobProof{Contract: spec.DoorVersion}
			r, ok, err := h.LastProof(ctx, m.Ask)
			if ok {
				out.Run = &r
			}
			return out, err
		})
}

// jobRunPage is the page of the runs ask names that one answer holds: up to
// ask's Limit, jobRunPageRows and spec.DoorPageBytes, though never less
// than one run, and whether more follow it.
func jobRunPage(ctx context.Context, h spec.JobHistory, ask spec.JobRunsAsk) ([]spec.JobRun, bool, error) {
	rows := jobRunPageRows
	if ask.Limit > 0 && ask.Limit < rows {
		rows = ask.Limit
	}
	ask.Limit = rows + 1
	runs, err := h.JobRuns(ctx, ask)
	if err != nil {
		return nil, false, err
	}
	out, size := []spec.JobRun{}, 0
	for i, r := range runs {
		line, err := json.Marshal(r)
		if err != nil {
			return nil, false, fmt.Errorf("the size of the %s run from %s: %w", r.Job, r.StartedAt, err)
		}
		size += len(line) + 1
		if i == rows || len(out) > 0 && size > spec.DoorPageBytes {
			return out, true, nil
		}
		out = append(out, r)
	}
	return out, false, nil
}
