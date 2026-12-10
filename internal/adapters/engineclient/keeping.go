package engineclient

import (
	"context"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Keeping is each listed fleet's keeping state: kept since, or held since
// after N ends, and its last round. A fleet the Engine was never handed is
// not in it.
func (c Client) Keeping(ctx context.Context) ([]spec.Keeping, error) {
	var out spec.EngineKeeping
	if err := c.call(ctx, http.MethodGet, spec.EngineKeepingPath, nil, &out); err != nil {
		return nil, err
	}
	return out.Fleets, contract(out.Contract)
}
