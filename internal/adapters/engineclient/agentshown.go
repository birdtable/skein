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
	ask := spec.EngineAgentsShownAsk{Contract: spec.DoorVersion, Project: project}
	if err := c.ask(ctx, spec.EngineAgentsShownPath, ask, &got); err != nil {
		return nil, err
	}
	return got.Shown, contract(got.Contract)
}

// DropShown is spec.ShownAgents's.
func (c Client) DropShown(ctx context.Context, project string, agents []string) error {
	return c.write(ctx, spec.EngineDropShownPath, spec.EngineDropShown{Contract: spec.DoorVersion, Project: project, Agents: agents})
}
