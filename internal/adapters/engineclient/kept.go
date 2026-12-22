package engineclient

// The sends counted and the CI waits kept, asked of the socket: spec.SendLog and spec.WaitRecord, each call one request.

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

var _ spec.EngineKept = Client{}

// CountSend is spec.SendLog's, as the engine's one writer counts it.
func (c Client) CountSend(ctx context.Context, s spec.SendCount) (int, error) {
	var got spec.EngineSentCount
	err := c.count(ctx, spec.EngineSentPath, spec.EngineSent{Contract: spec.DoorVersion, Project: s.Project,
		Agent: s.Agent, To: s.To, At: s.At, Window: s.Window, Limit: s.Limit}, &got)
	if err == nil {
		err = contract(got.Contract)
	}
	if err != nil {
		return 0, err
	}
	return got.Before, nil
}

// PutWait is spec.WaitRecord's.
func (c Client) PutWait(ctx context.Context, project string, w spec.Wait) error {
	return c.write(ctx, spec.EngineWaitPath, spec.EngineWait{Contract: spec.DoorVersion, Project: project, Wait: w})
}

// RemoveWait is spec.WaitRecord's.
func (c Client) RemoveWait(ctx context.Context, project string, w spec.Wait) error {
	return c.write(ctx, spec.EngineWaitDonePath, spec.EngineWait{Contract: spec.DoorVersion, Project: project, Wait: w})
}

// Waits is spec.WaitRecord's: the fleet's waits as the engine has
// committed them.
func (c Client) Waits(ctx context.Context, project string) ([]spec.Wait, error) {
	var got spec.EngineWaits
	err := c.ask(ctx, spec.EngineWaitsPath, spec.EngineWaitsAsk{Contract: spec.DoorVersion, Project: project}, &got)
	if err == nil {
		err = contract(got.Contract)
	}
	if err != nil {
		return nil, err
	}
	return got.Rows, nil
}

// count is ask as an act of ctx's step, for a write that answers what it
// found.
func (c Client) count(ctx context.Context, path string, m, out any) error {
	return step.Act(ctx, func(ctx context.Context) error { return c.ask(ctx, path, m, out) })
}

// ask posts m to path and reads the engine's answer into out.
func (c Client) ask(ctx context.Context, path string, m, out any) error {
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return c.call(ctx, http.MethodPost, path, body, out)
}
