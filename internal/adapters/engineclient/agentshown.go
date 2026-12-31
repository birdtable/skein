package engineclient

// What a screen shows of a fleet's agents, asked of the socket:
// spec.ShownAgents, each call one request.

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ShowAgents is spec.ShownAgents's.
func (c Client) ShowAgents(ctx context.Context, project string, shown []spec.AgentShown) error {
	return c.write(ctx, spec.EngineShowAgentsPath, spec.EngineShowAgents{Contract: spec.DoorVersion, Project: project, Shown: shown})
}

// AgentsShown is spec.ShownAgents's.
func (c Client) AgentsShown(ctx context.Context, project string) ([]spec.AgentShown, error) {
	var got spec.EngineAgentsShown
	err := c.ask(ctx, spec.EngineAgentsShownPath, spec.EngineAgentsShownAsk{Contract: spec.DoorVersion, Project: project}, &got)
	if err == nil {
		err = contract(got.Contract)
	}
	if err != nil {
		return nil, err
	}
	return got.Shown, nil
}
