package process

import (
	"context"
	"time"
)

// retryAfter is how soon a database whose scheduled backup was tried is
// tried again, where the schedule's own interval is longer.
const retryAfter = 15 * time.Minute

// scheduled keeps the machine's standing backup until ctx ends: each Tick it
// reads c.Schedule and backs up the databases that are due. A database is due
// when it has no backup, or its newest is Every old or dated after now, as
// the folder says, so a restart of the engine owes nothing twice. Without a
// c.Schedule it returns at once.
func (f *Fleets) scheduled(ctx context.Context, c Config, now func() time.Time) {
	if c.Schedule == nil {
		return
	}
	say := c.Say
	if say == nil {
		say = func(string, ...any) {}
	}
	every := c.Tick
	if every <= 0 {
		every = time.Minute
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	tried, unread := map[string]time.Time{}, ""
	for {
		s, err := c.Schedule()
		switch {
		case err != nil && err.Error() != unread:
			unread = err.Error()
			say("the backup schedule can't be read, so no scheduled backup is made: %v", err)
		case err == nil:
			unread = ""
		}
		if err == nil && s.Every > 0 {
			for _, b := range f.backup(ctx, s.To, s.Keep, due(s.To, s.Every, now(), tried, say)) {
				if b.Error != "" {
					say("%s was not backed up whole: %s", b.Database, b.Error)
				}
			}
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
func due(folder string, every time.Duration, at time.Time, tried map[string]time.Time, say func(string, ...any)) func(Copier, string) bool {
	return func(c Copier, name string) bool {
		if t, ok := tried[name]; ok && at.Sub(t) >= 0 && at.Sub(t) < min(every, retryAfter) {
			return false
		}
		_, last, err := c.Last(folder, name)
		if err != nil {
			tried[name] = at
			say("when %s was last backed up can't be read, so it is not backed up: %v", name, err)
			return false
		}
		if !last.IsZero() && !last.After(at) && at.Sub(last) < every {
			return false
		}
		tried[name] = at
		return true
	}
}
