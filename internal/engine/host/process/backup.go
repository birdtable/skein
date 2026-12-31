package process

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Last is each held database's newest backup in folder, in Backup's order:
// door's Backer.
func (f *Fleets) Last(folder string) []spec.DatabaseBackup {
	if f.upkeep == nil {
		return f.noUpkeep()
	}
	return f.upkeep.Last(f, folder)
}

// Backup backs up the machine's database, then each owned fleet's by name,
// into folder: door's Backer. Writes go on while it runs, and a let-go or
// the engine's stop waits for it, so no database closes under a copy.
func (f *Fleets) Backup(ctx context.Context, folder string, keep int) []spec.DatabaseBackup {
	if f.upkeep == nil {
		return f.noUpkeep()
	}
	return f.upkeep.Backup(ctx, f, folder, keep)
}

// noUpkeep is an entry for each held database of an engine with no Upkeep.
func (f *Fleets) noUpkeep() []spec.DatabaseBackup {
	var out []spec.DatabaseBackup
	for _, h := range f.Held() {
		out = append(out, spec.DatabaseBackup{Database: h.Name, Error: "this engine makes no backup"})
	}
	return out
}
