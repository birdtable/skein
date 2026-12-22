package wire

// The machine's registry of projects, which the Orchestrator's code reads
// through spec.ProjectRosters: who another project's agent answers to.

import "github.com/birdtable/skein/internal/registry"

func wireRegistry() {
	registry.Wire()
}
