package engineclient

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// PutQueued sends q, one row of the fleet q.Project's queue, and returns
// once the engine has committed it: spec.ErrRefusedRow where the record
// refuses the row. A row with Seq 0 is the agent's open row of its action,
// or the fleet's next.
func (c Client) PutQueued(ctx context.Context, q spec.Queued) error {
	return c.write(ctx, spec.EngineQueueRowPath, spec.QueuedOf(q))
}

// Queued are the fleet project's queue rows not done, in seq order, as the
// engine has committed them: spec.ErrEngineNotOwned when it does not own
// the fleet.
func (c Client) Queued(ctx context.Context, project string) ([]spec.Queued, error) {
	body, err := json.Marshal(spec.EngineQueueAsk{Contract: spec.ContractVersion, Project: project})
	if err != nil {
		return nil, err
	}
	var got spec.EngineQueue
	if err := c.call(ctx, http.MethodPost, spec.EngineQueueOpenPath, body, &got); err != nil {
		return nil, err
	}
	if err := contract(got.Contract); err != nil {
		return nil, err
	}
	return got.Queued(), nil
}

// PutTimer sends t, one timer of the fleet t.Project, and returns once the
// engine has committed it: spec.ErrRefusedRow where the record refuses it.
func (c Client) PutTimer(ctx context.Context, t spec.Timer) error {
	return c.write(ctx, spec.EngineTimerPath, spec.TimerOf(t))
}
