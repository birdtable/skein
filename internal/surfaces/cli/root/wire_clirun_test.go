package root

import (
	"context"
	"sync"

	"github.com/birdtable/skein/internal/facts/clirun"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// kept is the run records' events as an engine would take them.
var kept = &keptRows{} //nolint:gochecknoglobals // the test's engine, wired once

type keptRows struct {
	mu   sync.Mutex
	rows []spec.SpoolEvent
	down bool
}

func (k *keptRows) PutMachineEvents(_ context.Context, events []spec.SpoolEvent) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.down {
		return spec.ErrEngineDown
	}
	k.rows = append(k.rows, events...)
	return nil
}

func init() { //nolint:gochecknoinits // registers the adapter, as cmd/skein's wiring does
	clirun.Wire(func(string) spec.MachineEvents { return kept })
}
