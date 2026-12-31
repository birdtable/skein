package process

// Who holds and who waits for the machine's job slots, kept as rows of the
// machine's database: the slots' files are read as they move, and a row is
// written only when what it says changed.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/engine/host/hosting"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const (
	// slotsAgain is how soon the slots are read again after a look that did
	// not settle: rows that could not be written, or a holder whose note is
	// not there, which a job has for an instant as it begins and ends, with
	// no file moving after it.
	slotsAgain = 2 * time.Second
	// slotsMost is the longest between two looks: what a notice that was
	// lost can delay a row by, and a holder that was killed, whose slot is
	// let go with no file moving.
	slotsMost = time.Minute
)

// JobSlots is how the engine reads the machine's job slots.
type JobSlots struct {
	// Read is each queue as its files say it now, or why no queue can be
	// told; one that alone can't be read says so itself.
	Read func() ([]spec.SlotQueue, error)
	// Moved, when not nil, has the files watched and is told once one of
	// them moved. It is called before each look, so a folder new since is
	// watched too; nil from it is no notice.
	Moved func() <-chan struct{}
}

// slotsDatabase is what keeps the slots' rows: the machine's database.
type slotsDatabase interface {
	spec.MachineSlots
	RoomHeld(ctx context.Context, machine string) ([]spec.RoomHolding, error)
}

// keepsSlots keeps the machine's job slot rows as c.Slots reads them, until
// ctx ends.
func (f *Fleets) keepsSlots(ctx context.Context, c Config, now func() time.Time) {
	if c.Slots.Read == nil || c.Machine == "" {
		return
	}
	k := slotKeeper{c: c, now: now, say: said(c.Say)}
	for {
		var moved <-chan struct{}
		if c.Slots.Moved != nil { // before the look, so what moves after it is told
			moved = c.Slots.Moved()
		}
		next := slotsMost
		if !k.look(ctx, f.slotRows()) {
			next = slotsAgain
		}
		select {
		case <-ctx.Done():
			return
		case <-moved:
		case <-time.After(next):
		}
	}
}

// slotRows is the machine's database as the slots' rows need it, nil while
// none is open.
func (f *Fleets) slotRows() slotsDatabase {
	f.mu.Lock()
	defer f.mu.Unlock()
	db, ok := f.machine.(slotsDatabase)
	if !ok {
		return nil
	}
	return db
}

// slotKeeper is what the loop remembers between looks: the rows as its
// database db has them, and what it last said went wrong.
type slotKeeper struct {
	c    Config
	now  func() time.Time
	say  func(format string, a ...any)
	db   slotsDatabase
	last []spec.RoomHolding
	why  string
}

// look reads the slots once and writes what changed, and is whether it
// settled: false has the next look come soon.
func (k *slotKeeper) look(ctx context.Context, db slotsDatabase) bool {
	if db == nil { // a restore has it closed
		return false
	}
	queues, rerr := k.c.Slots.Read()
	unread := ""
	if rerr != nil {
		unread = rerr.Error()
	}
	werr := k.write(ctx, db, queues, unread)
	if ctx.Err() != nil {
		return true
	}
	why := ""
	if err := errors.Join(rerr, werr); err != nil {
		why = err.Error()
	}
	switch {
	case why != "" && why != k.why:
		k.say("who holds the machine's job slots is not kept: %s", why)
	case why == "" && k.why != "":
		k.say("who holds the machine's job slots is kept again")
	}
	k.why = why
	return werr == nil && !slices.ContainsFunc(k.last, func(h spec.RoomHolding) bool { return h.Slot.Command == spec.SlotUnread })
}

// write has db say what queues does. The rows of a database new to k, as this
// engine starts and after a restore, were read by another run or are its
// backup's, so none of them says since when this one reads.
func (k *slotKeeper) write(ctx context.Context, db slotsDatabase, queues []spec.SlotQueue, unread string) error {
	if k.db != db {
		held, err := db.RoomHeld(ctx, k.c.Machine)
		if err != nil {
			return err
		}
		held = slices.DeleteFunc(held, func(h spec.RoomHolding) bool { return h.Resource != spec.RoomJobSlot })
		slices.SortFunc(held, func(a, b spec.RoomHolding) int { return strings.Compare(a.Holder, b.Holder) })
		for i := range held {
			held[i].Slot.ReadSince = time.Time{}
		}
		k.db, k.last = db, held
	}
	rows := hosting.SlotRows(k.c.Machine, queues, unread, k.last, k.now())
	if slices.EqualFunc(rows, k.last, spec.RoomHolding.Same) {
		return nil
	}
	if err := db.ShowSlots(ctx, k.c.Machine, rows); err != nil {
		k.db = nil // what it has now is read again
		return err
	}
	k.last = rows
	return nil
}
