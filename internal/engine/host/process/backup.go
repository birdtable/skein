package process

import (
	"context"
	"io"
	"maps"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Copier backs up db, one that Databases opened, into folder under name,
// keeping the newest keep, and answers the file it wrote. A Databases that
// is none makes no backup.
type Copier interface {
	Copy(ctx context.Context, db io.Closer, folder, name string, keep int) (string, error)
}

// Backup backs up the machine's database, then each owned fleet's by name,
// into folder: door's Backer. Writes go on while it runs, and a let-go or
// the engine's stop waits for it, so no database closes under a copy.
func (f *Fleets) Backup(ctx context.Context, folder string, keep int) []spec.DatabaseBackup {
	f.copying.RLock()
	defer f.copying.RUnlock()
	f.mu.Lock()
	machine, copier, dbs := f.machine, f.copier, maps.Clone(f.dbs)
	f.mu.Unlock()
	var out []spec.DatabaseBackup
	one := func(name string, db io.Closer) {
		b := spec.DatabaseBackup{Database: name}
		if copier == nil {
			b.Error = "this engine makes no backup"
		} else if path, err := copier.Copy(ctx, db, folder, name, keep); err != nil {
			b.Path, b.Error = path, err.Error()
		} else {
			b.Path = path
		}
		out = append(out, b)
	}
	if machine != nil {
		one("machine", machine)
	}
	for _, name := range slices.Sorted(maps.Keys(dbs)) {
		one("fleet-"+name, dbs[name])
	}
	return out
}
