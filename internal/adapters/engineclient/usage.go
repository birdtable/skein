package engineclient

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.EngineUsage = Client{}

// Usage is q's tokens of a fleet, from the engine's rows:
// spec.ErrEngineNotOwned when the engine does not own the fleet.
func (c Client) Usage(ctx context.Context, q spec.UsageAsk) (spec.FleetUsage, error) {
	q.Contract = spec.ContractVersion
	body, err := json.Marshal(q)
	if err != nil {
		return spec.FleetUsage{}, err
	}
	var got spec.EngineUsageRows
	if err := c.call(ctx, http.MethodPost, spec.EngineUsagePath, body, &got); err != nil {
		return spec.FleetUsage{}, err
	}
	if err := contract(got.Contract); err != nil {
		return spec.FleetUsage{}, err
	}
	return got.Usage, nil
}
