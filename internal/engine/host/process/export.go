package process

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Exports exports db, a fleet's database that Databases opened, into a new
// folder name beside it, checks what it wrote and answers it. A Databases
// that is none makes no export.
type Exports interface {
	Export(ctx context.Context, db FleetDatabase, name string) (spec.EngineExported, error)
}

// Export exports the database of the owned fleet named fleet into a new
// folder name beside it: door's Exporter. Writes go on while it runs, and a
// let-go or the engine's stop waits for it, so no database closes under an
// export.
func (f *Fleets) Export(ctx context.Context, fleet, name string) (spec.EngineExported, error) {
	if !paths.IsName(fleet) {
		return spec.EngineExported{}, fmt.Errorf("%w: %q is not a name skein.toml allows a project", door.ErrInvalid, fleet)
	}
	defer f.caughtUp()
	f.copying.RLock()
	defer f.copying.RUnlock()
	f.mu.Lock()
	_, owned := f.owned[fleet]
	db, exports := f.dbs[fleet], f.exports
	f.mu.Unlock()
	switch {
	case !owned:
		return spec.EngineExported{}, fmt.Errorf("%q is %w by this engine", fleet, door.ErrNotOwned)
	case db == nil || exports == nil:
		return spec.EngineExported{}, errors.New("this engine holds no database to export")
	}
	return exports.Export(ctx, db, name)
}
