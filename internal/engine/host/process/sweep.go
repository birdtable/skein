package process

// The long notes' files no note needs any more, which the engine removes at
// the pace its databases are swept (database/upkeep, through Config.Upkeep).

import (
	"cmp"
	"context"
	"io"
	"maps"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Upkeep keeps the databases the engine holds open in shape
// (database/upkeep's Keeper). Three are loops until ctx ends: Sweep ages
// their detail out and compacts them, Measure writes how big each is into the
// machine's database, Scheduled keeps the standing backup. Tidying is whether
// a sweep runs now, under which the engine does not rest. The rest are asked
// for: the engine closes no database under one, and has the one a Restore
// replaces closed.
type Upkeep interface {
	Sweep(ctx context.Context, held spec.HeldDatabases)
	Measure(ctx context.Context, held spec.HeldDatabases)
	Scheduled(ctx context.Context, held spec.HeldDatabases)
	Tidying() bool
	Backup(ctx context.Context, held spec.HeldDatabases, folder string, keep int) []spec.DatabaseBackup
	Last(held spec.HeldDatabases, folder string) []spec.DatabaseBackup
	Restore(ctx context.Context, fleet, backup string) (string, error)
	Export(ctx context.Context, db io.Closer, fleet, name string) (spec.EngineExported, error)
	Footprints(ctx context.Context, held spec.HeldDatabases) []spec.EngineDatabase
}

// Held is the databases the engine holds open now: spec.HeldDatabases.
func (f *Fleets) Held() []spec.HeldDatabase {
	f.mu.Lock()
	defer f.mu.Unlock()
	var all []spec.HeldDatabase
	if f.machine != nil {
		all = append(all, spec.HeldDatabase{Name: "machine", DB: f.machine})
	}
	for _, name := range slices.Sorted(maps.Keys(f.dbs)) {
		all = append(all, spec.HeldDatabase{Name: "fleet-" + name, Fleet: name, DB: f.dbs[name]})
	}
	return all
}

// WhileOpen does do to the databases Held answers, and none closes until it
// returns: a let-go, a restore and the engine's stop wait for it.
func (f *Fleets) WhileOpen(do func([]spec.HeldDatabase)) {
	defer f.caughtUp()
	f.copying.RLock()
	defer f.copying.RUnlock()
	do(f.Held())
}

// tidies is whether the engine cleans its data now: a sweep of its
// databases, or of the notes' files.
func (f *Fleets) tidies(c Config) bool {
	return f.tidying.Load() || c.Upkeep != nil && c.Upkeep.Tidying()
}

// sweepingNotes removes the long notes' files no note needs of each owned
// fleet whose last removal is the rule's Every old, each Tick, until ctx
// ends. A rule that can't be read removes none, which the sweep of the
// databases says. Without c.Sweep or c.Notes it returns at once.
func (f *Fleets) sweepingNotes(ctx context.Context, c Config, now func() time.Time) {
	if c.Sweep == nil || c.Notes == nil {
		return
	}
	tick := time.NewTicker(cmp.Or(max(c.Tick, 0), time.Minute))
	defer tick.Stop()
	last := map[string]time.Time{}
	for {
		f.tidying.Store(true) // the engine does not rest under it (rest.go)
		for name, db := range f.databases() {
			rule, err := c.Sweep(name)
			if t, ok := last[name]; err == nil && ok && now().Sub(t) < rule.Every {
				continue
			}
			last[name] = now()
			if nk, ok := db.(spec.NoteKeeper); ok && err == nil && rule.NoteKeepDays > 0 {
				sweepNotes(ctx, c, name, nk, now().AddDate(0, 0, -rule.NoteKeepDays))
			}
		}
		f.tidying.Store(false)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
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
