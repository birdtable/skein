package upkeep

// The sweep: each held fleet's database ages its detail out once every
// rule's Every, its ledger told table by table, and then the machine's.

import (
	"context"
	"io"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/retain"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Sweep sweeps each fleet's database in held whose last sweep is Every old,
// each Tick, until ctx ends. The first sweep of each is at the start: a
// sweep again before Every deletes nothing it would not. No database closes
// during a round, so none is restored between a delete and its ledger line.
// Without k.Rule it returns at once.
func (k *Keeper) Sweep(ctx context.Context, held spec.HeldDatabases) {
	if k.Rule == nil {
		return
	}
	every := k.Tick
	if every <= 0 {
		every = time.Minute
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	last := map[string]time.Time{}
	for {
		held.WhileOpen(func(all []spec.HeldDatabase) { k.sweepAll(ctx, all, last) })
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// sweepAll sweeps each of all that is due by last, the fleets' first and
// then the machine's.
func (k *Keeper) sweepAll(ctx context.Context, all []spec.HeldDatabase, last map[string]time.Time) {
	k.tidying.Store(true) // the program that holds them does not rest under it
	defer k.tidying.Store(false)
	defer k.working(len(all))()
	for _, h := range all {
		if h.Fleet == machineKey {
			continue
		}
		rule, ok := k.ruleOf(ctx, all, h.Fleet, h.Fleet+"'s")
		if !ok {
			continue
		}
		if t, ok := last[h.Fleet]; ok && k.now().Sub(t) < rule.Every {
			continue
		}
		last[h.Fleet] = k.now()
		k.sweep(ctx, h.Fleet, h.DB, rule, k.now())
	}
	for _, h := range all {
		if h.Fleet == machineKey {
			k.sweepMachine(ctx, all, h.DB, last)
		}
	}
}

// ruleOf is k.Rule's answer for fleet, whose database is called whose, and
// false where it has none: said once, until the reason is another, and asked
// again at the next Tick, since its settings may be written by then.
func (k *Keeper) ruleOf(ctx context.Context, all []spec.HeldDatabase, fleet, whose string) (spec.SweepRule, bool) {
	rule, err := k.Rule(ctx, all, fleet)
	if err == nil {
		delete(k.unruled, fleet)
		return rule, true
	}
	if why := err.Error(); k.unruled[fleet] != why {
		k.say("%s database is not swept: %v", whose, err)
		if k.unruled == nil {
			k.unruled = map[string]string{}
		}
		k.unruled[fleet] = why
	}
	return rule, false
}

// sweep ages name's detail and its calls out under rule at at, adds a line
// for each table to its ledger, and compacts its file where rows went or the
// file is past its size limit. What fails is said, and the loop goes on
// (R9).
func (k *Keeper) sweep(ctx context.Context, name string, db io.Closer, rule spec.SweepRule, at time.Time) {
	var deleted int64
	if rule.KeepDays > 0 {
		deleted += k.sweepDetail(ctx, name, db, rule, at)
	}
	sized, over := k.sweepToSize(ctx, name, db, rule, at)
	deleted += sized
	if es, ok := db.(spec.EdgeSweeper); ok && (rule.EdgeOKDays > 0 || rule.EdgeFailedDays > 0) {
		swept, err := es.SweepEdges(ctx, cutoffOf(at, rule.EdgeOKDays), cutoffOf(at, rule.EdgeFailedDays))
		if err != nil {
			k.say("%s's calls were not swept whole: %v", name, err)
		}
		deleted += k.ledgerSwept(ctx, name, db, swept, at, rule)
	}
	if deleted > 0 || over {
		_, _ = k.compact(ctx, k.compactRule(over), name, db) //nolint:errcheck // it said a failure itself, and the loop goes on (R9)
	}
}

// sweepDetail ages name's detail out under rule at at, says in its ledger
// what went from each table, and answers how many rows went. A database
// that can't be swept is left as it is.
func (k *Keeper) sweepDetail(ctx context.Context, name string, db io.Closer, rule spec.SweepRule, at time.Time) (deleted int64) {
	sw, ok := db.(spec.Sweeper)
	if !ok {
		return 0
	}
	swept, err := sw.Sweep(ctx, at.AddDate(0, 0, -rule.KeepDays))
	if err != nil {
		k.say("%s's database was not swept whole: %v", name, err)
	}
	return k.ledgerSwept(ctx, name, db, swept, at, rule)
}

// ledgerSwept says in name's ledger what a sweep under rule at at took from
// each table swept, and answers how many rows went in all.
func (k *Keeper) ledgerSwept(ctx context.Context, name string, db io.Closer, swept []spec.Swept, at time.Time, rule spec.SweepRule) (deleted int64) {
	for _, s := range swept {
		deleted += s.Deleted
		line, err := ledger.SweptLine(k.Host, name, k.By, at, s, rule)
		if err == nil {
			// The program may be ending, and the rows are gone all the same.
			err = k.tell(context.WithoutCancel(ctx), name, db, line)
		}
		if err != nil {
			k.say("%s's history does not say what the sweep of %s did: %v", name, s.Table, err)
		}
	}
	return deleted
}

// machineKey is the machine's database among a sweep's last times: no fleet
// is named "".
const machineKey = ""

// sweepMachine rolls up and deletes the machine's database's rows of skein's
// outside calls under its rule, once every Every, and compacts its file where
// rows went or the file is past its size limit; its rule is k.Rule's of no
// fleet. What fails is said, and the loop goes on (R9).
func (k *Keeper) sweepMachine(ctx context.Context, all []spec.HeldDatabase, db io.Closer, last map[string]time.Time) {
	es, ok := db.(spec.EdgeSweeper)
	if !ok {
		return
	}
	rule, ok := k.ruleOf(ctx, all, machineKey, "the machine's")
	if !ok {
		return
	}
	if t, ok := last[machineKey]; ok && k.now().Sub(t) < rule.Every {
		return
	}
	last[machineKey] = k.now()
	at := k.now()
	var deleted int64
	if rule.EdgeOKDays > 0 || rule.EdgeFailedDays > 0 {
		swept, err := es.SweepEdges(ctx, cutoffOf(at, rule.EdgeOKDays), cutoffOf(at, rule.EdgeFailedDays))
		if err != nil {
			k.say("the machine's calls were not swept whole: %v", err)
		}
		for _, s := range swept {
			deleted += s.Deleted
		}
	}
	used, ok := es.(spec.UsedSizer)
	over := ok && k.overSize("machine", rule.MaxBytes)
	if over {
		deleted += k.toSize(ctx, sizeLimit{name: "the machine", used: used, limit: rule.MaxBytes, keep: sizeFrom(rule.EdgeOKDays, retain.DefaultEdgeOKDays), least: time.Hour, at: at,
			steps: trimStep(es)})
	}
	if deleted > 0 || over {
		_, _ = k.compact(ctx, k.compactRule(over), machineKey, db) //nolint:errcheck // it said a failure itself, and the loop goes on (R9)
	}
}

// sweepToSize deletes name's oldest rows, its outside calls' first and then
// its detail past what rule's KeepDays keeps, until its database is under
// rule's MaxBytes, says in its ledger what each step took, and is how many
// rows went and whether its file was past the limit.
func (k *Keeper) sweepToSize(ctx context.Context, name string, db io.Closer, rule spec.SweepRule, at time.Time) (int64, bool) {
	sw, ok := db.(spec.Sweeper)
	used, sized := db.(spec.UsedSizer)
	if !ok || !sized || !k.overSize("fleet-"+name, rule.MaxBytes) {
		return 0, false
	}
	steps := []sizeStep{}
	for _, trim := range trimStep(db) {
		steps = append(steps, func(ctx context.Context, cutoff time.Time) ([]spec.Swept, error) {
			swept, err := trim(ctx, cutoff)
			k.ledgerSwept(ctx, name, db, swept, at, sizeRule(rule, cutoff, at))
			return swept, err
		})
	}
	steps = append(steps, func(ctx context.Context, cutoff time.Time) ([]spec.Swept, error) {
		swept, err := sw.Sweep(ctx, cutoff)
		k.ledgerSwept(ctx, name, db, swept, at, sizeRule(rule, cutoff, at))
		return swept, err
	})
	return k.toSize(ctx, sizeLimit{name: name, used: used, limit: rule.MaxBytes, keep: sizeFrom(rule.KeepDays, retain.DefaultKeepDays), least: time.Hour, at: at, steps: steps}), true
}

// compactRule is the rule of the compaction that follows a sweep: where the
// file was past its size limit, whatever share of it is free is enough,
// since the file is what the limit holds, whether or not the limit deleted
// rows; otherwise k.Compact as it is. On the Mac's 622 MB file of 10 Dec the
// 512 MiB limit freed 18% of its blocks, under the rule's quarter, and the
// file would have kept its size; on its 601 MiB file that evening the used
// blocks were 441 MiB, the limit deleted nothing, and nothing compacted it.
func (k *Keeper) compactRule(pastLimit bool) spec.CompactRule {
	rule := k.Compact
	if pastLimit {
		rule.MinFree = 0
	}
	return rule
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
