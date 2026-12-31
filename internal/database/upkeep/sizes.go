package upkeep

// How big each database is, measured into the machine's database (#747):
// doctor and the morning report read each one's growth from these rows.

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// measureEvery is how often the databases are measured. Each measure writes
// over the day's row, so a day keeps its last.
const measureEvery = time.Hour

// Measure writes the size of the machine's database in held and of each
// fleet's into the machine's database, now and every measureEvery until ctx
// ends. Without k.Disk or k.Host it measures nothing, nor while held holds
// none, and it looks again each k.Tick (a minute when 0). A measure that fails
// is said once until it changes, and the loop goes on (R9).
func (k *Keeper) Measure(ctx context.Context, held spec.HeldDatabases) {
	if k.Disk == nil || k.Host == "" {
		return
	}
	tick := time.NewTicker(cmp.Or(max(k.Tick, 0), time.Minute))
	defer tick.Stop()
	last := ""
	var at time.Time // of the last measure
	for {
		if all, now := held.Held(), k.now(); len(all) > 0 && (at.IsZero() || now.Sub(at) >= measureEvery) {
			at = now
			err := k.measure(ctx, all, now)
			if err != nil && err.Error() != last {
				k.say("the databases' sizes are not kept: %v", err)
			}
			if last = ""; err != nil {
				last = err.Error()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// measure writes one row a database at at: its bytes, or why they could not
// be read, which is kept as unread, never 0 (R5).
func (k *Keeper) measure(ctx context.Context, all []spec.HeldDatabase, at time.Time) error {
	i := slices.IndexFunc(all, func(h spec.HeldDatabase) bool { return h.Fleet == machineKey })
	if i < 0 {
		return errors.New("there is no machine's database open")
	}
	db, ok := all[i].DB.(spec.DatabaseSizes)
	if !ok {
		return errors.New("there is no machine's database open")
	}
	var errs []error
	for _, h := range all {
		s := spec.DatabaseSize{Machine: k.Host, Database: h.Name, Day: spec.SizeDay(at), MeasuredAt: at.UTC().Truncate(time.Microsecond)}
		n, err := k.Disk.Size(h.Name)
		if s.Bytes = n; err != nil {
			s.Bytes, s.Unread = 0, err.Error()
		}
		errs = append(errs, db.PutDatabaseSize(ctx, s))
	}
	return errors.Join(errs...)
}
