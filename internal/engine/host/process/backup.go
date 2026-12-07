package process

import (
	"context"
	"io"
	"maps"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Copier backs up db, one that Databases opened, into folder under name,
// keeping the newest keep, and answers the file it wrote. Last is when the
// newest backup of name there was taken, the zero time for none. A Databases
// that is no Copier makes no backup.
type Copier interface {
	Copy(ctx context.Context, db io.Closer, folder, name string, keep int) (string, error)
	Last(folder, name string) (time.Time, error)
}

// Backup backs up the machine's database, then each owned fleet's by name,
// into folder: door's Backer. Writes go on while it runs, and a let-go or
// the engine's stop waits for it, so no database closes under a copy.
func (f *Fleets) Backup(ctx context.Context, folder string, keep int) []spec.DatabaseBackup {
	return f.backup(ctx, folder, keep, func(Copier, string) bool { return true })
}

// backup is Backup of the databases want says yes to.
func (f *Fleets) backup(ctx context.Context, folder string, keep int, want func(Copier, string) bool) []spec.DatabaseBackup {
	f.copying.RLock()
	defer f.copying.RUnlock()
	f.mu.Lock()
	machine, copier, dbs := f.machine, f.copier, maps.Clone(f.dbs)
	f.mu.Unlock()
	var out []spec.DatabaseBackup
	one := func(name string, db io.Closer) {
		if copier != nil && !want(copier, name) {
			return
		}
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
