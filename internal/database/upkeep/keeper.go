package upkeep

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Keeper keeps the databases a program holds open in shape: it ages their
// detail out, holds each file to its size limit, compacts what a sweep freed,
// measures what each takes, backs them up, restores and exports them. The
// program hands it the open databases, and answers for closing none under it.
type Keeper struct {
	// Disk reaches the databases' files. nil, a build that opens no database,
	// holds no size limit, measures nothing and copies nothing.
	Disk Disk
	// Host is this machine's name on the ledger's chains and the sizes' rows.
	Host string
	// By is the program that does the upkeep, as a ledger line names it; "" is
	// the Engine.
	By string
	// Rule is how long a fleet's database, or the machine's for "", keeps its
	// detail, read among the open databases (RuleIn) again each Tick (a
	// minute when 0), so a change takes no restart. nil sweeps nothing.
	Rule func(ctx context.Context, open []spec.HeldDatabase, fleet string) (spec.SweepRule, error)
	Tick time.Duration
	// Schedule is the standing backup, read as Rule is (ScheduleIn). nil makes
	// none.
	Schedule func(ctx context.Context, open []spec.HeldDatabase) (spec.BackupSchedule, error)
	// Compact is when a database whose sweep deleted rows, or whose compaction
	// is ordered, is compacted.
	Compact spec.CompactRule
	// Now is the clock; time.Now when nil.
	Now func() time.Time
	// Say, when not nil, is told what a sweep, a compaction, a measure or a
	// scheduled backup could not do.
	Say func(format string, a ...any)

	// hold, set by Keep, keeps the program while a piece of work runs.
	hold    func() (release func())
	tidying atomic.Bool
	// unruled is why each fleet had no rule at the last look, the sweep's own.
	unruled map[string]string
}

// A Disk is the databases' files, each database by the name a backup gives
// it, "machine" or "fleet-<name>": Databases.
type Disk interface {
	// Size is the bytes the database takes, and Files its file's and its
	// write-ahead log's apart.
	Size(name string) (int64, error)
	Files(name string) (file, wal int64, err error)
	// Copy backs db up into folder, keeping the newest keep, and answers the
	// file it wrote. Last is the newest backup there and when it was taken,
	// both zero for none.
	Copy(ctx context.Context, db io.Closer, folder, name string, keep int) (string, error)
	Last(folder, name string) (string, time.Time, error)
	// Restore puts the file backup in the place of the closed database of
	// fleet, "" for the machine's, and answers where the replaced one is kept.
	Restore(ctx context.Context, fleet, backup string) (string, error)
	// Export writes db to a new folder name beside it, and checks it.
	Export(ctx context.Context, db io.Closer, name string) (spec.EngineExported, error)
}

// Tidying is whether a sweep runs now, a compaction among its work.
func (k *Keeper) Tidying() bool { return k.tidying.Load() }

// Keep keeps the databases in shape until ctx ends: it sweeps those in swept
// (Sweep), and backs up and measures those in copied (Scheduled, Measure),
// side by side. hold keeps the program that calls it while a sweep or a
// backup runs, and not between them.
func (k *Keeper) Keep(ctx context.Context, swept, copied spec.HeldDatabases, hold func() (release func())) {
	k.hold = hold
	var loops sync.WaitGroup
	loops.Go(func() { k.Sweep(ctx, swept) })
	loops.Go(func() { k.Scheduled(ctx, copied) })
	loops.Go(func() { k.Measure(ctx, copied) })
	loops.Wait()
}

// working holds the program for work on n databases, none for 0.
func (k *Keeper) working(n int) (release func()) {
	if k.hold == nil || n == 0 {
		return func() {}
	}
	return k.hold()
}

func (k *Keeper) now() time.Time {
	if k.Now == nil {
		return time.Now()
	}
	return k.Now()
}

func (k *Keeper) say(format string, a ...any) {
	if k.Say != nil {
		k.Say(format, a...)
	}
}

// tell adds line to the ledger of name's database, which seals it onto its
// machine's chain as it writes it: a line another writer adds meanwhile takes
// no place this one was made for.
func (k *Keeper) tell(ctx context.Context, name string, db io.Closer, line []byte) error {
	r, ok := db.(spec.LedgerRecorder)
	if !ok {
		return errors.New("this database keeps no ledger")
	}
	return r.RecordLine(ctx, name, line)
}
