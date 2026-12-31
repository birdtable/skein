package upkeep

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// retryAfter is how soon a database whose scheduled backup was tried is
// tried again, where the schedule's own interval is longer.
const retryAfter = 15 * time.Minute

// Last is each database's newest backup in folder, in held's order.
func (k *Keeper) Last(held spec.HeldDatabases, folder string) []spec.DatabaseBackup {
	return k.each(held, func(_ spec.HeldDatabase, b *spec.DatabaseBackup) bool {
		var err error
		if b.Path, b.Taken, err = k.Disk.Last(folder, b.Database); err != nil {
			b.Error = err.Error()
		}
		return true
	})
}

// Backup backs each database in held up into folder, keeping the newest keep
// of each. Writes go on while it runs, and one that fails stops none of the
// others.
func (k *Keeper) Backup(ctx context.Context, held spec.HeldDatabases, folder string, keep int) []spec.DatabaseBackup {
	return k.backup(ctx, held, folder, keep, func(string) bool { return true })
}

// backup is Backup of the databases want says yes to.
func (k *Keeper) backup(ctx context.Context, held spec.HeldDatabases, folder string, keep int, want func(string) bool) []spec.DatabaseBackup {
	return k.each(held, func(h spec.HeldDatabase, b *spec.DatabaseBackup) bool {
		if !want(h.Name) {
			return false
		}
		path, err := k.Disk.Copy(ctx, h.DB, folder, h.Name, keep)
		if b.Path = path; err != nil {
			b.Error = err.Error()
		}
		return true
	})
}

// each does do to each database in held, none closed meanwhile, and answers
// the entries do says yes to.
func (k *Keeper) each(held spec.HeldDatabases, do func(spec.HeldDatabase, *spec.DatabaseBackup) bool) []spec.DatabaseBackup {
	var out []spec.DatabaseBackup
	held.WhileOpen(func(all []spec.HeldDatabase) {
		for _, h := range all {
			b := spec.DatabaseBackup{Database: h.Name}
			if k.Disk == nil {
				b.Error = "this engine makes no backup"
			} else if !do(h, &b) {
				continue
			}
			out = append(out, b)
		}
	})
	return out
}

// Restore puts the file backup in the place of the closed database of fleet,
// "" for the machine's, and answers where the replaced one is kept. The
// program closes the database before, and opens it after.
func (k *Keeper) Restore(ctx context.Context, fleet, backup string) (string, error) {
	if k.Disk == nil {
		return "", errors.New("this engine restores no database")
	}
	return k.Disk.Restore(ctx, fleet, backup)
}

// Export exports db, the database of fleet, which the program keeps open
// meanwhile, into a new folder name beside it, checks what it wrote and
// answers it. The fleet's ledger says what it wrote, or what failed, once it
// is done, so the files do not hold that line. A ledger that takes no line is
// said by k.Say, and the export stands.
func (k *Keeper) Export(ctx context.Context, db io.Closer, fleet, name string) (spec.EngineExported, error) {
	if k.Disk == nil {
		return spec.EngineExported{}, errors.New("this engine holds no database to export")
	}
	got, err := k.Disk.Export(ctx, db, name)
	// Whoever asked may have gone, and the line is still owed.
	lerr := k.tell(context.WithoutCancel(ctx), db, func(head spec.Head) ([]byte, error) {
		return ledger.ExportedLine(head, k.Host, fleet, k.now(), got, err)
	})
	if lerr != nil {
		k.say("%s's history does not say what its export did: %v", fleet, lerr)
	}
	return got, err
}
