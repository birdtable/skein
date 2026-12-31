package process

import (
	"cmp"
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet's database opens in one place, openOne, and a let-go closes it
// outside the lock, in shut, so the other fleets' calls do not wait the
// close out: a close waits for the reads still running. A reopen of the
// fleet waits for that close to end, since DuckDB keeps a database by its
// path until its close completes. A fleet's open, and each hand-out of its
// database to a caller (Rows, Ledger), is its last use; the engine's own
// loops (the clock, the sweep, the weighing) read databases() and are none,
// so an idle close (idle.go) never closes a database a call holds.

// Opens has each fleet's database opened by d, in ctx, and whether one was
// ever made read there: the engine's own databases, as Run hands them in.
func (f *Fleets) Opens(ctx context.Context, d Databases) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.open = func(name string) (FleetDatabase, error) { return d.Fleet(ctx, name) }
	f.has = d.Has
}

// openOne is the fleet name's open database, or one opened now and wired as
// take wires one, once a close of it still running has ended; f.mu is held,
// and let go while it waits. f.open is set. None opens once the engine closed
// them to stop: ErrEngineDown, as its socket's callers read by then.
func (f *Fleets) openOne(name string) (FleetDatabase, error) {
	for {
		if db, ok := f.dbs[name]; ok {
			return db, nil
		}
		ch, closing := f.closing[name]
		if !closing {
			break
		}
		f.mu.Unlock()
		<-ch
		f.mu.Lock()
	}
	if f.ended {
		return nil, fmt.Errorf("%w: it has closed its databases to stop", spec.ErrEngineDown)
	}
	db, err := f.open(name)
	if err != nil {
		return nil, err
	}
	f.dbs[name] = db
	f.used[name] = f.now()
	f.wire(name, db)
	f.opened()
	return db, nil
}

// wire gives the fleet name's database db a memory, which each write db
// confirms drops what it may have moved from, and hears of a restore from it.
// One that says no write of its own is read every time.
func (f *Fleets) wire(name string, db FleetDatabase) {
	f.tellsReplaced(name, db)
	if c, ok := db.(confirmer); ok {
		m := &memory{}
		f.memories[name] = m
		c.Confirmed(m.confirmed)
	}
}

// handOut is db, given to a caller as the fleet name's: its last use now unless
// it is the Engine's own work, which never keeps a quiet fleet open;
// f.mu is held.
func (f *Fleets) handOut(ctx context.Context, name string, db FleetDatabase) FleetDatabase {
	if door.AskerFrom(ctx) != door.OwnWork { // the Engine's own work is no use of it, an unnamed asker is
		f.used[name] = f.now()
		f.lastUse[name] = f.used[name]
		f.usedBy[name] = cmp.Or(door.AskerFrom(ctx), "unnamed")
	}
	return db
}

// shut closes the fleet name's database, if one is open, and is what its
// Close said: taken off the map under f.mu, its memory with it, closed with f.mu let
// go, and a reopen of it waiting until the close ends; f.mu is held, and
// held again when shut returns.
func (f *Fleets) shut(name string) error {
	db, ok := f.dbs[name]
	if !ok {
		return nil
	}
	delete(f.dbs, name)
	delete(f.used, name)
	delete(f.memories, name)
	ch := make(chan struct{})
	f.closing[name] = ch
	f.mu.Unlock()
	err := f.ends.close(name, db)
	f.mu.Lock()
	delete(f.closing, name)
	close(ch)
	return err
}
