package process

// Each account's usage windows, kept as rows of the machine's database: the
// switcher's files are read as they move, and a row is written only when what
// it says changed.

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/engine/host/hosting"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// SwitcherReads is how the engine reads the account switcher.
type SwitcherReads struct {
	// Read is the switcher now; spec.ErrNoSwitcher is none on this machine.
	Read func() (spec.SwitcherSight, error)
	// Moved is as JobSlots'.
	Moved func() <-chan struct{}
	// MaxAge is how old an account's reading may be before it is unread.
	MaxAge time.Duration
}

// accountsDatabase is what keeps the accounts' rows: the machine's database.
type accountsDatabase interface{ spec.MachineAccounts }

// keepsAccounts keeps the machine's account_windows rows as c.Accounts reads
// them, until ctx ends.
func (f *Fleets) keepsAccounts(ctx context.Context, c Config, now func() time.Time) {
	if c.Accounts.Read == nil || c.Machine == "" {
		return
	}
	k := accountKeeper{c: c, now: now, say: said(c.Say)}
	for {
		var moved <-chan struct{}
		if c.Accounts.Moved != nil { // before the look, so what moves after it is told
			moved = c.Accounts.Moved()
		}
		f.mu.Lock()
		db, open := f.machine.(accountsDatabase)
		f.mu.Unlock()
		next := slotsMost
		if !open || !k.look(ctx, db) { // none while a restore has it closed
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

// accountKeeper is what the loop remembers between looks.
type accountKeeper struct {
	c    Config
	now  func() time.Time
	say  func(format string, a ...any)
	db   accountsDatabase
	last []spec.AccountWindow
	why  string
}

// look reads the switcher once and writes what changed, and is whether the
// rows are written.
func (k *accountKeeper) look(ctx context.Context, db accountsDatabase) bool {
	sight, rerr := k.c.Accounts.Read()
	if errors.Is(rerr, spec.ErrNoSwitcher) {
		sight, rerr = spec.SwitcherSight{}, nil
	}
	werr := k.write(ctx, db, sight, rerr != nil || len(sight.Rows) == 0 && len(sight.Unread) > 0)
	if ctx.Err() != nil {
		return true
	}
	why := ""
	if err := errors.Join(rerr, werr); err != nil {
		why = err.Error()
	}
	switch {
	case why != "" && why != k.why:
		k.say("the accounts' limits are not kept: %s", why)
	case why == "" && k.why != "":
		k.say("the accounts' limits are kept again")
	}
	k.why = why
	return werr == nil
}

// write has db say what sight does. A database new to k has rows of another
// run, so none of them says since when this one reads.
func (k *accountKeeper) write(ctx context.Context, db accountsDatabase, sight spec.SwitcherSight, unread bool) error {
	if k.db != db {
		held, err := db.AccountWindows(ctx, k.c.Machine)
		if err != nil {
			return err
		}
		for i := range held {
			held[i].ReadSince = time.Time{}
		}
		k.db, k.last = db, held
	}
	rows := hosting.AccountRows(k.c.Machine, sight, unread, k.last, k.now(), k.c.Accounts.MaxAge)
	if slices.EqualFunc(rows, k.last, spec.AccountWindow.Same) {
		return nil
	}
	if err := db.ShowAccountWindows(ctx, k.c.Machine, rows); err != nil {
		k.db = nil // what it has now is read again
		return err
	}
	k.last = rows
	return nil
}
