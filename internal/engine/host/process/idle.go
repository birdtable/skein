package process

import (
	"context"
	"slices"
	"time"
)

// idling closes each fleet's database unused for c.IdleClose, each Tick
// (a minute when 0), until ctx ends: the fleet stays owned, and its next
// call opens its database again (open.go), so the engine's memory follows
// the fleets in use. Without c.IdleClose it returns at once.
func (f *Fleets) idling(ctx context.Context, c Config, now func() time.Time) {
	if c.IdleClose <= 0 {
		return
	}
	say := said(c.Say)
	every := c.Tick
	if every <= 0 {
		every = time.Minute
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		f.CloseIdle(now(), c.IdleClose, say)
	}
}

// CloseIdle closes the database of each fleet last used idle or more before
// at, its open or its last hand-out (open.go), and names those it closed. A
// round while a backup or an export reads a database whole, or a fleet is
// let go, closes nothing; a fleet used while an earlier close of the round
// ran keeps its database. A close that fails is said.
func (f *Fleets) CloseIdle(at time.Time, idle time.Duration, say func(string, ...any)) []string {
	defer f.caughtUp()
	if !f.copying.TryLock() {
		return nil
	}
	defer f.copying.Unlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	var names []string
	for name := range f.dbs {
		if u, ok := f.used[name]; ok && at.Sub(u) >= idle {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	var closed []string
	for _, name := range names {
		if u, ok := f.used[name]; !ok || at.Sub(u) < idle { // used while shut let f.mu go
			continue
		}
		if err := f.shut(name); err != nil {
			say("%s's database, unused for %s, did not close: %v", name, idle, err)
			continue
		}
		closed = append(closed, name)
		say("%s's database is closed, unused for %s; its next call opens it again", name, idle)
	}
	return closed
}
