package upkeep

import (
	"cmp"
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Scheduled keeps the standing backup of the databases in held until ctx
// ends: each k.Tick it reads k.Schedule and backs up the databases that are
// due. A database is due when it has no backup, or its newest is Every old or
// dated after now, as the folder says, so a restart owes nothing twice.
// Without k.Schedule or k.Disk it returns at once.
func (k *Keeper) Scheduled(ctx context.Context, held spec.HeldDatabases) {
	if k.Schedule == nil || k.Disk == nil {
		return
	}
	tick := time.NewTicker(cmp.Or(max(k.Tick, 0), time.Minute))
	defer tick.Stop()
	tried, unread := map[string]time.Time{}, ""
	for {
		var s spec.BackupSchedule
		var err error
		open := held.Held()
		if len(open) > 0 { // with none there is nothing to back up, nor to read it in
			s, err = k.Schedule(ctx, open)
		}
		switch {
		case err != nil && err.Error() != unread:
			unread = err.Error()
			k.say("the backup schedule can't be read, so no scheduled backup is made: %v", err)
		case err == nil:
			unread = ""
		}
		if err == nil && s.Every > 0 {
			release := k.working(len(open))
			for _, b := range k.backup(ctx, held, s.To, s.Keep, k.due(s.To, s.Every, k.now(), tried)) {
				if b.Error != "" {
					k.say("%s was not backed up whole: %s", b.Database, b.Error)
				}
			}
			release()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// due says whether the database name is to be backed up into folder at at,
// and notes in tried each it says yes to.
func (k *Keeper) due(folder string, every time.Duration, at time.Time, tried map[string]time.Time) func(string) bool {
	return func(name string) bool {
		if t, ok := tried[name]; ok && at.Sub(t) >= 0 && at.Sub(t) < min(every, retryAfter) {
			return false
		}
		_, last, err := k.Disk.Last(folder, name)
		if err != nil {
			tried[name] = at
			k.say("when %s was last backed up can't be read, so it is not backed up: %v", name, err)
			return false
		}
		if !last.IsZero() && !last.After(at) && at.Sub(last) < every {
			return false
		}
		tried[name] = at
		return true
	}
}
