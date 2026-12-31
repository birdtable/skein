package process

// The sweep: each owned fleet's database ages its detail out once every
// rule's Every, its ledger told table by table, and the long notes' files
// no note needs any more are removed.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/retain"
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
		f.tidying.Store(true) // the engine does not rest under it (rest.go)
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
		f.sweepMachine(ctx, c, last, now)
		f.tidying.Store(false)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// sweep ages name's detail and its calls out under rule at at, adds a line
// for each table to its ledger, compacts its file where rows went or the
// file is past its size limit, and
// removes the long notes' files no note needs. What fails is said, and the
// engine goes on (R9).
func (f *Fleets) sweep(ctx context.Context, c Config, name string, db FleetDatabase, rule spec.SweepRule, at time.Time) {
	var deleted int64
	if rule.KeepDays > 0 {
		deleted += sweepDetail(ctx, c, name, db, rule, at)
	}
	sized, over := sweepToSize(ctx, c, name, db, rule, at)
	deleted += sized
	if es, ok := db.(spec.EdgeSweeper); ok && (rule.EdgeOKDays > 0 || rule.EdgeFailedDays > 0) {
		swept, err := es.SweepEdges(ctx, cutoffOf(at, rule.EdgeOKDays), cutoffOf(at, rule.EdgeFailedDays))
		if err != nil {
			said(c.Say)("%s's calls were not swept whole: %v", name, err)
		}
		deleted += ledgerSwept(ctx, c, name, db, swept, sweptLine(c, name, at, rule))
	}
	if deleted > 0 || over {
		compact(ctx, sizeCompact(c, over), name, db)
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
	return ledgerSwept(ctx, c, name, db, swept, sweptLine(c, name, at, rule))
}

// sweptLine is name's ledger line of what a sweep under rule at at did to a
// table.
func sweptLine(c Config, name string, at time.Time, rule spec.SweepRule) func(spec.Head, spec.Swept) ([]byte, error) {
	return func(head spec.Head, s spec.Swept) ([]byte, error) { return c.Swept(head, c.Machine, name, at, s, rule) }
}

// ledgerSwept says in name's ledger, each line as line makes it, what went
// from each table swept, and answers how many rows went in all.
func ledgerSwept(ctx context.Context, c Config, name string, db FleetDatabase, swept []spec.Swept, line func(spec.Head, spec.Swept) ([]byte, error)) (deleted int64) {
	say := said(c.Say)
	for _, s := range swept {
		deleted += s.Deleted
		head, err := db.Head(ctx, c.Machine)
		var b []byte
		if err == nil {
			b, err = line(head, s)
		}
		if err == nil {
			_, err = db.Append(ctx, b)
		}
		if err != nil {
			say("%s's history does not say what the sweep of %s did: %v", name, s.Table, err)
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

// machineKey is the machine's database among a sweep's last times: no fleet
// is named "".
const machineKey = ""

// sweepMachine rolls up and deletes the machine's database's rows of skein's
// outside calls under machine.toml's [store], once every Every, and compacts
// its file where rows went or the file is past its size limit; its rule is c.Sweep's of no fleet. What fails is
// said, and the engine goes on (R9).
func (f *Fleets) sweepMachine(ctx context.Context, c Config, last map[string]time.Time, now func() time.Time) {
	f.mu.Lock()
	es, ok := f.machine.(spec.EdgeSweeper)
	f.mu.Unlock()
	if !ok {
		return
	}
	say := said(c.Say)
	rule, err := c.Sweep(machineKey)
	if err != nil {
		if _, tried := last[machineKey]; !tried {
			say("the machine's database is not swept: its [store] can't be read: %v", err)
		}
		last[machineKey] = now()
		return
	}
	if t, ok := last[machineKey]; ok && now().Sub(t) < rule.Every {
		return
	}
	last[machineKey] = now()
	at := now()
	var deleted int64
	if rule.EdgeOKDays > 0 || rule.EdgeFailedDays > 0 {
		swept, err := es.SweepEdges(ctx, cutoffOf(at, rule.EdgeOKDays), cutoffOf(at, rule.EdgeFailedDays))
		if err != nil {
			say("the machine's calls were not swept whole: %v", err)
		}
		for _, s := range swept {
			deleted += s.Deleted
		}
	}
	used, ok := es.(spec.UsedSizer)
	over := ok && overSize(c, "machine", rule.MaxBytes)
	if over {
		deleted += toSize(ctx, c, sizeLimit{name: "the machine", used: used, limit: rule.MaxBytes, keep: sizeFrom(rule.EdgeOKDays, retain.DefaultEdgeOKDays), least: time.Hour, at: at,
			steps: trimStep(es)})
	}
	if deleted > 0 || over {
		compactMachine(ctx, sizeCompact(c, over), es)
	}
}

// sweepToSize deletes name's oldest rows, its outside calls' first and then
// its detail past what rule's KeepDays keeps, until its database is under
// rule's MaxBytes, says in its ledger what each step took, and is how many
// rows went and whether its file was past the limit.
func sweepToSize(ctx context.Context, c Config, name string, db FleetDatabase, rule spec.SweepRule, at time.Time) (int64, bool) {
	sw, ok := db.(spec.Sweeper)
	used, sized := db.(spec.UsedSizer)
	if !ok || !sized || !overSize(c, "fleet-"+name, rule.MaxBytes) {
		return 0, false
	}
	line := func(cutoff time.Time) func(spec.Head, spec.Swept) ([]byte, error) {
		return sweptLine(c, name, at, sizeRule(rule, cutoff, at))
	}
	steps := []sizeStep{}
	for _, trim := range trimStep(db) {
		steps = append(steps, func(ctx context.Context, cutoff time.Time) ([]spec.Swept, error) {
			swept, err := trim(ctx, cutoff)
			ledgerSwept(ctx, c, name, db, swept, line(cutoff))
			return swept, err
		})
	}
	steps = append(steps, func(ctx context.Context, cutoff time.Time) ([]spec.Swept, error) {
		swept, err := sw.Sweep(ctx, cutoff)
		ledgerSwept(ctx, c, name, db, swept, line(cutoff))
		return swept, err
	})
	return toSize(ctx, c, sizeLimit{name: name, used: used, limit: rule.MaxBytes, keep: sizeFrom(rule.KeepDays, retain.DefaultKeepDays), least: time.Hour, at: at, steps: steps}), true
}

// sizeCompact is c with the compaction that follows a sweep: where the
// file was past its size limit, whatever share of it is free is enough,
// since the file is what the limit holds, whether or not the limit deleted
// rows; otherwise c's own rule. On the Mac's 622 MB file of 10 Dec the 512
// MiB limit freed 18% of its blocks, under the rule's quarter, and the file
// would have kept its size; on its 601 MiB file that evening the used
// blocks were 441 MiB, the limit deleted nothing, and nothing compacted it.
func sizeCompact(c Config, pastLimit bool) Config {
	if pastLimit {
		c.Compact.MinFree = 0
	}
	return c
}

// cutoffOf is the cut-off of rows kept days at at: the zero time, before
// every row, where days is retain.Forever.
func cutoffOf(at time.Time, days int) time.Time {
	if days == retain.Forever {
		return time.Time{}
	}
	return at.AddDate(0, 0, -days)
}

// sizeFrom is how far back an age limit of days keeps, from which the size
// limit's steps start: def days' where it keeps rows for good.
func sizeFrom(days, def int) time.Duration {
	if days == retain.Forever {
		days = def
	}
	return time.Duration(days) * 24 * time.Hour
}
