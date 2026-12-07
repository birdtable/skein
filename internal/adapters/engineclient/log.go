package engineclient

import (
	"context"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.EngineLogs = Client{}

// Log asks the engine for the end of its log.
func (c Client) Log(ctx context.Context) (spec.EngineLog, error) { //nolint:dupl // one Read per route, each its own answer's type
	var out spec.EngineLog
	if err := c.call(ctx, http.MethodGet, spec.EngineLogPath, nil, &out); err != nil {
		return spec.EngineLog{}, err
	}
	return out, contract(out.Contract)
}
