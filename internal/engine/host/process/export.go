package process

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Export exports the database of the owned fleet named fleet into a new
// folder name beside it: door's Exporter. Writes go on while it runs, and a
// let-go or the engine's stop waits for it, so no database closes under an
// export.
func (f *Fleets) Export(ctx context.Context, fleet, name string) (spec.EngineExported, error) {
	if !paths.IsName(fleet) {
		return spec.EngineExported{}, fmt.Errorf("%w: %q is not a name skein.toml allows a fleet", door.ErrInvalid, fleet)
	}
	defer f.caughtUp()
	f.copying.RLock()
	defer f.copying.RUnlock()
	f.mu.Lock()
	_, owned := f.owned[fleet]
	db := f.dbs[fleet]
	f.mu.Unlock()
	switch {
	case !owned:
		return spec.EngineExported{}, fmt.Errorf("%q is %w by this engine", fleet, door.ErrNotOwned)
	case db == nil || f.upkeep == nil:
		return spec.EngineExported{}, errors.New("this engine holds no database to export")
	}
	return f.upkeep.Export(ctx, db, fleet, name)
}
