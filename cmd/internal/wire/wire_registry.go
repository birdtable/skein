package wire

// The machine's registry of projects, which the Orchestrator's code reads
// through spec.ProjectRosters: who another project's agent answers to. And
// its projects opened, which the view serves through spec.ProjectOpener.

import (
	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/facts/registry"
)

func wireRegistry() {
	registry.Wire()
	projectscope.Wire()
}
