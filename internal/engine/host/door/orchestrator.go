package door

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// OrchestratorPath is the write of the one place that orchestrates a fleet.
const OrchestratorPath = spec.EngineOrchestratorPath

// orchestratorHead is where an EngineOrchestrator holds its contract, and
// the fleet it names.
func orchestratorHead(m *spec.EngineOrchestrator) (contract *int, fleet string) {
	return &m.Contract, m.Project
}

// putOrchestrator records m's row as its fleet's Orchestrator, through r.
func putOrchestrator(ctx context.Context, r Rows, m *spec.EngineOrchestrator) error {
	return r.PutOrchestrator(ctx, m.Row())
}
