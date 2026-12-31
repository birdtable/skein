package door

// The calls for what a screen shows of an owned fleet's agents, rows of the
// fleet's database.

import (
	"context"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// agentShownRoutes adds the put, the read and the drop to mux, reaching k.
func agentShownRoutes(mux *http.ServeMux, k Keeper) {
	write(mux, k, spec.EngineShowAgentsPath, showAgentsHead, showAgents)
	ask(mux, k, spec.EngineAgentsShownPath, func(m *spec.EngineAgentsShownAsk) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineAgentsShownAsk) (any, error) {
			shown, err := r.AgentsShown(ctx, m.Project)
			return spec.EngineAgentsShown{Contract: spec.DoorVersion, Shown: shown}, err
		})
	write(mux, k, spec.EngineDropShownPath, dropShownHead, dropShown)
}

func showAgentsHead(m *spec.EngineShowAgents) (contract *int, fleet string) {
	return &m.Contract, m.Project
}

func showAgents(ctx context.Context, r Rows, m *spec.EngineShowAgents) error {
	return r.ShowAgents(ctx, m.Project, m.Shown)
}

func dropShownHead(m *spec.EngineDropShown) (contract *int, fleet string) {
	return &m.Contract, m.Project
}

func dropShown(ctx context.Context, r Rows, m *spec.EngineDropShown) error {
	return r.DropShown(ctx, m.Project, m.Agents)
}
