package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapShownAgents returns a spec.ShownAgents that calls shown through r, one
// edge event per call, its target the fleet it names, and l, the engine
// door's row, registered in Linked; it is an error only where Register
// refuses l. It holds no state of its own and changes no argument and no
// result, so a value not told stays so (R5).
func WrapShownAgents(shown spec.ShownAgents, r *Recorder, l Link) (spec.ShownAgents, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return shownAgentsEdge{shown: shown, r: r, adapter: l.Adapter}, nil
}

type shownAgentsEdge struct {
	shown   spec.ShownAgents
	r       *Recorder
	adapter string
}

// ShowAgents is spec.ShownAgents' ShowAgents, recorded.
func (w shownAgentsEdge) ShowAgents(ctx context.Context, project string, shown []spec.AgentShown) error {
	return w.r.CallContext(ctx, w.adapter, "show-agents", project, func() (Sent, error) {
		return Sent{}, w.shown.ShowAgents(ctx, project, shown)
	})
}

// AgentsShown is spec.ShownAgents' AgentsShown, recorded.
func (w shownAgentsEdge) AgentsShown(ctx context.Context, project string) ([]spec.AgentShown, error) {
	return recorded(ctx, w.r, w.adapter, "agents-shown", project, func() ([]spec.AgentShown, error) {
		return w.shown.AgentsShown(ctx, project)
	})
}

// DropShown is spec.ShownAgents' DropShown, recorded.
func (w shownAgentsEdge) DropShown(ctx context.Context, project string, agents []string) error {
	return w.r.CallContext(ctx, w.adapter, "drop-shown", project, func() (Sent, error) {
		return Sent{}, w.shown.DropShown(ctx, project, agents)
	})
}
