package engineclient

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.HoldRows = Client{}

// Holds is spec.HoldRows': every hold of project, none where it has no
// database.
func (c Client) Holds(ctx context.Context, project string) ([]spec.StopHold, error) {
	body, err := json.Marshal(spec.EngineHoldsAsk{Contract: spec.DoorVersion, Project: project})
	if err != nil {
		return nil, err
	}
	var out spec.EngineHolds
	if err := c.call(ctx, http.MethodPost, spec.EngineHoldsReadPath, body, &out); err != nil {
		return nil, err
	}
	out.Project = project
	return out.Of(), contract(out.Contract)
}

// PutHolds is spec.HoldRows': holds kept by their fleet's one writer, in
// place of their agents' rows. holds all name one fleet.
func (c Client) PutHolds(ctx context.Context, holds []spec.StopHold, overStops bool) error {
	if len(holds) == 0 {
		return nil
	}
	m := spec.HoldsOf(holds[0].Project, holds)
	return c.write(ctx, spec.EngineHoldsPutPath, spec.EngineHoldsPut{Contract: spec.DoorVersion, Project: m.Project, Holds: m.Holds, OverStops: overStops})
}

// ReleaseHolds is spec.HoldRows': the agents the release of scope took out
// of project's holds.
func (c Client) ReleaseHolds(ctx context.Context, project string, agents []string, scope string) ([]string, error) {
	body, err := json.Marshal(spec.EngineHoldsRelease{Contract: spec.DoorVersion, Project: project, Agents: agents, Scope: scope})
	if err != nil {
		return nil, err
	}
	var out spec.EngineReleased
	if err := c.call(ctx, http.MethodPost, spec.EngineHoldsReleasePath, body, &out); err != nil {
		return nil, err
	}
	return out.Agents, contract(out.Contract)
}
