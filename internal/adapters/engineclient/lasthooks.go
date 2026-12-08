package engineclient

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.EngineLastHooks = Client{}

// LastHooks is q's last hook event per session: spec.ErrEngineNotOwned when
// the engine does not own the fleet.
func (c Client) LastHooks(ctx context.Context, q spec.LastHooksAsk) ([]spec.LastHook, error) {
	q.Contract = spec.ContractVersion
	body, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	var got spec.EngineLastHookRows
	if err := c.call(ctx, http.MethodPost, spec.EngineLastHooksPath, body, &got); err != nil {
		return nil, err
	}
	if err := contract(got.Contract); err != nil {
		return nil, err
	}
	return got.Hooks, nil
}
