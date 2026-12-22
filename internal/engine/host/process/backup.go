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
// keeping the newest keep, and answers the file it wrote. Last is the newest
// backup of name there and when it was taken, both zero for none. A Databases
// that is no Copier makes no backup.
type Copier interface {
	Copy(ctx context.Context, db io.Closer, folder, name string, keep int) (string, error)
	Last(folder, name string) (string, time.Time, error)
}

// Last is each held database's newest backup in folder, in Backup's order:
// door's Backer.
func (f *Fleets) Last(folder string) []spec.DatabaseBackup {
	return f.each(func(c Copier, b *spec.DatabaseBackup, _ io.Closer) bool {
		var err error
		if b.Path, b.Taken, err = c.Last(folder, b.Database); err != nil {
			b.Error = err.Error()
		}
		return true
	})
}

// Backup backs up the machine's database, then each owned fleet's by name,
// into folder: door's Backer. Writes go on while it runs, and a let-go or
// the engine's stop waits for it, so no database closes under a copy.
func (f *Fleets) Backup(ctx context.Context, folder string, keep int) []spec.DatabaseBackup {
	return f.backup(ctx, folder, keep, func(Copier, string) bool { return true })
}

// backup is Backup of the databases want says yes to.
func (f *Fleets) backup(ctx context.Context, folder string, keep int, want func(Copier, string) bool) []spec.DatabaseBackup {
	return f.each(func(c Copier, b *spec.DatabaseBackup, db io.Closer) bool {
		if !want(c, b.Database) {
			return false
		}
		path, err := c.Copy(ctx, db, folder, b.Database, keep)
		if b.Path = path; err != nil {
			b.Error = err.Error()
		}
		return true
	})
}

// each does do to the machine's database, then each owned fleet's by name,
// and answers the entries do says yes to. No database closes meanwhile.
func (f *Fleets) each(do func(Copier, *spec.DatabaseBackup, io.Closer) bool) []spec.DatabaseBackup {
	defer f.caughtUp()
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
		} else if !do(copier, &b, db) {
			return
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
