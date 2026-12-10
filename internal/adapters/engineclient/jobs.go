package engineclient

import (
	"context"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Jobs is what the Engine's background jobs are doing: the writers and the
// intake behind them, each busy with what since when, and what waits.
func (c Client) Jobs(ctx context.Context) (spec.EngineJobs, error) { //nolint:dupl // one Read per route, each its own answer's type
	var out spec.EngineJobs
	if err := c.call(ctx, http.MethodGet, spec.EngineJobsPath, nil, &out); err != nil {
		return spec.EngineJobs{}, err
	}
	return out, contract(out.Contract)
}

var _ spec.JobsRead = Client{}
