package event

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Register wires Send as the build's record of an event (spec.SpoolAppend):
// the Orchestrator's watch step records its notices there. The restore puts
// back what was wired before.
func Register() func() {
	return spec.RegisterSpoolAppend(func(ctx context.Context, state string, events spec.EngineEvents, e spec.SpoolEvent) error {
		return Send(ctx, events, paths.Dirs{State: state}, e)
	})
}
