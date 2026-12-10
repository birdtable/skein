package process

// The sweep: each owned fleet's database ages its detail out once every
// rule's Every, its ledger told table by table, and the long notes' files
// no note needs any more are removed.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// SweptLine is the ledger line after head on machine's chain that says what
// a sweep of project's database did to one table at at, under rule.
type SweptLine func(head spec.Head, machine, project string, at time.Time, s spec.Swept, rule spec.SweepRule) ([]byte, error)

// sweeping sweeps each owned fleet's database whose last sweep is Every old,
// each Tick, until ctx ends. The first sweep of each is at the engine's
// start: a sweep again before Every deletes nothing it would not. Without
// c.Sweep or c.Swept it returns at once.
func (f *Fleets) sweeping(ctx context.Context, c Config, now func() time.Time) {
	if c.Sweep == nil || c.Swept == nil {
		return
	}
	say := said(c.Say)
	every := c.Tick
	if every <= 0 {
		every = time.Minute
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	last := map[string]time.Time{}
	for {
		for name, db := range f.databases() {
			rule, err := c.Sweep(name)
			if err != nil {
				if _, tried := last[name]; !tried {
					say("%s's database is not swept: its keep_days can't be read: %v", name, err)
				}
				last[name] = now()
				continue
			}
			if t, ok := last[name]; ok && now().Sub(t) < rule.Every {
				continue
			}
			last[name] = now()
			f.sweep(ctx, c, name, db, rule, now())
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// sweep ages name's detail out under rule at at, adds a line for each table
// to its ledger, compacts its file where rows went, and removes the long
// notes' files no note needs. What fails is said, and the engine goes on
// (R9).
func (f *Fleets) sweep(ctx context.Context, c Config, name string, db FleetDatabase, rule spec.SweepRule, at time.Time) {
	if rule.KeepDays > 0 && sweepDetail(ctx, c, name, db, rule, at) > 0 {
		compact(ctx, c, name, db)
	}
	if nk, ok := db.(spec.NoteKeeper); ok && c.Notes != nil && rule.NoteKeepDays > 0 {
		sweepNotes(ctx, c, name, nk, at.AddDate(0, 0, -rule.NoteKeepDays))
	}
}

// sweepDetail ages name's detail out under rule at at, says in its ledger
// what went from each table, and answers how many rows went. A database
// that can't be swept is left as it is.
func sweepDetail(ctx context.Context, c Config, name string, db FleetDatabase, rule spec.SweepRule, at time.Time) (deleted int64) {
	sw, ok := db.(spec.Sweeper)
	if !ok {
		return 0
	}
	say := said(c.Say)
	swept, err := sw.Sweep(ctx, at.AddDate(0, 0, -rule.KeepDays))
	if err != nil {
		say("%s's database was not swept whole: %v", name, err)
	}
	for _, s := range swept {
		deleted += s.Deleted
		head, err := db.Head(ctx, c.Machine)
		var line []byte
		if err == nil {
			line, err = c.Swept(head, c.Machine, name, at, s, rule)
		}
		if err == nil {
			_, err = db.Append(ctx, line)
		}
		if err != nil {
			say("%s's ledger does not say what the sweep of %s did: %v", name, s.Table, err)
		}
	}
	return deleted
}

// sweepNotes removes name's long notes' files written before since that no
// note taken since, or not yet taken, names.
func sweepNotes(ctx context.Context, c Config, name string, nk spec.NoteKeeper, since time.Time) {
	say := said(c.Say)
	old, err := c.Notes.Old(name, since)
	if err != nil {
		say("%s's long notes are not all read: %v", name, err)
	}
	for _, p := range old {
		needed, err := nk.NoteNeeded(ctx, p, since)
		if err == nil && !needed {
			err = c.Notes.Remove(p)
		}
		if err != nil {
			say("%s's long note %s is kept: %v", name, p, err)
		}
	}
}
