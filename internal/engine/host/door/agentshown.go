package door

// The calls for what a screen shows of an owned fleet's agents, rows of the
// fleet's database.

import (
	"context"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// agentShownRoutes adds the put and the read to mux, reaching k.
func agentShownRoutes(mux *http.ServeMux, k Keeper) {
	write(mux, k, spec.EngineShowAgentsPath, func(m *spec.EngineShowAgents) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineShowAgents) error {
			return r.ShowAgents(ctx, m.Project, m.Shown)
		})
	ask(mux, k, spec.EngineAgentsShownPath, func(m *spec.EngineAgentsShownAsk) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineAgentsShownAsk) (any, error) {
			shown, err := r.AgentsShown(ctx, m.Project)
			return spec.EngineAgentsShown{Contract: spec.DoorVersion, Shown: shown}, err
		})
}
