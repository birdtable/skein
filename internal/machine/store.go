package machine

// [store]: how long this machine's databases keep the detail of what a
// session did, and how often the Engine sweeps them; [inbox]: how long a
// long note's file is kept once delivered. The defaults are retain's.

import (
	"os"
	"time"

	"github.com/birdtable/skein/internal/kernel/retain"
)

// Store is [store]. KeepDays is how many days a database keeps a session's
// detail, a fleet's unless its skein.toml's [record] keep_days says
// otherwise; SweepEvery is how often the Engine sweeps, a duration of 1h or
// more. Unset, each is retain's default.
type Store struct {
	KeepDays   *int   `toml:"keep_days"`
	SweepEvery string `toml:"sweep_every"`
}

// Inbox is [inbox]. NoteKeepDays is how many days a long note's file is
// kept after its delivery; unset, retain.DefaultNoteKeepDays.
type Inbox struct {
	NoteKeepDays *int `toml:"note_keep_days"`
}

// KeepDays is [store] keep_days, or retain.DefaultKeepDays where it is unset.
func (c Config) KeepDays() int { return retain.Days(c.Store.KeepDays, retain.DefaultKeepDays) }

// NoteKeepDays is [inbox] note_keep_days, or retain.DefaultNoteKeepDays
// where it is unset.
func (c Config) NoteKeepDays() int {
	return retain.Days(c.Inbox.NoteKeepDays, retain.DefaultNoteKeepDays)
}

// SweepEvery is [store] sweep_every, or retain.DefaultSweepEvery where it is
// unset or not one check takes.
func (c Config) SweepEvery() time.Duration {
	d, err := retain.SweepEvery(c.Store.SweepEvery, retain.DefaultSweepEvery)
	if err != nil {
		return retain.DefaultSweepEvery
	}
	return d
}

// checkStore is what is wrong with [store] and [inbox], nil for none.
func (c Config) checkStore() []error {
	var errs []error
	if n := c.Store.KeepDays; n != nil {
		if err := retain.CheckDays("store.keep_days", *n); err != nil {
			errs = append(errs, err)
		}
	}
	if _, err := retain.SweepEvery(c.Store.SweepEvery, retain.DefaultSweepEvery); err != nil {
		errs = append(errs, err)
	}
	if n := c.Inbox.NoteKeepDays; n != nil {
		if err := retain.CheckDays("inbox.note_keep_days", *n); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// ConfigVersion is the version of the machine.toml at path as it is now,
// the one a sweep's ledger line names.
func ConfigVersion(path string) (string, error) {
	b, err := os.ReadFile(path) //nolint:gosec // machine.toml, skein's own config
	if err != nil {
		return "", err
	}
	return retain.Version(b), nil
}
