package spec

import (
	"errors"
	"time"
)

// The Accounts slot: what an account may spend and what a session spent on. The struct
// Account in reading.go stays where it is; this is the interface a reader fills. The core
// compiles without a filler, and the adapters come later. Interface only: no adapter, and
// no method returns a credential, since skein holds none.

// A Quota is one account's room as its reader last read it. None is a declared answer, a
// reader with no limit to read, and is different from unread. Used, Limit and ResetAt are
// the window nearest its limit; FiveHour and SevenDay are each window, for a guard that
// weighs each (#2063). It stays comparable, so a zero Quota is still == Quota{}.
type Quota struct {
	None       bool
	Used       float64
	Limit      float64
	ResetAt    time.Time
	Confidence string
	// Label is the account's own label, which may differ from the home it was asked by.
	Label string
	// ReadAt is when the reader last read it, zero when it does not say.
	ReadAt time.Time
	// NoSession is an account read with no five-hour window.
	NoSession          bool
	FiveHour, SevenDay Window
	// Unread is why an account Movable lists could not be read, "" when it was: a list
	// keeps the account and says so, never a zero in its place.
	Unread string
	// Scoped is the account's model-scoped weekly windows, nil where the
	// reading holds none. A pointer, so a Quota still compares to the zero
	// one an unread account answers (#2065).
	Scoped *ScopedWeeks
}

// ScopedWeeks are an account's model-scoped weekly windows, by the name its
// reader gives each, and Why why they could not be read: then Windows is
// nil and the account's other windows are still read.
type ScopedWeeks struct {
	Windows []ScopedUse
	Why     string
}

// A Window is one limit window of an account: whether it was read, the share of it used,
// in percent, and when it resets, zero when the reset was not read.
type Window struct {
	Read  bool
	Pct   float64
	Reset time.Time
}

// ErrUnmanaged is what Movable returns for a home no switcher manages, or a machine with
// none: a declared answer, never unread, wrapped with which.
var ErrUnmanaged = errors.New("unmanaged")

// A Basis is what paid for a session: its billing class and the units it is counted in.
type Basis struct {
	Class Class
	Units string
}

// A Class is a billing class an account can be: "subscription:<label>", "apikey:<NAME>",
// "cloud:<profile>" or "local:<endpoint>". An apikey names its variable, never its value.
type Class string

// Accounts reads accounts, read only.
type Accounts interface {
	// Reading returns the account's room. An account it cannot read is ErrUnread with a
	// reason, never a zero.
	Reading(label string) (Quota, error)
	// Classes lists the billing classes this reader knows.
	Classes() []Class
	// Basis returns what paid for a session, ErrUnread where its home is unknown.
	Basis(session string) (Basis, error)
	// Movable returns the accounts a start in the home label could be moved to, each as
	// Reading reads it, and whether the switcher moves that home's starts at all: a pinned
	// home has none. A home no switcher manages is ErrUnmanaged; one it cannot read is
	// ErrUnread with a reason.
	Movable(label string) (others []Quota, switched bool, err error)
}

// A ConfigHome is one config home a start can run in, as the accounts
// adapter found it: the runtime is handed these and reads no switcher of
// its own, so one reader decides which homes there are.
type ConfigHome struct {
	// Label is how skein names it everywhere outside this machine: the
	// account's alias, account-<n>, machine.toml's label, or "default".
	Label string
	Dir   string
	// Source is which of the three found it.
	Source string
	// Default is the home claude uses with CLAUDE_CONFIG_DIR unset, so a
	// call in it runs with the variable unset.
	Default bool
	// Switched is a home whose login cswap rewrites: its account is
	// whichever is active when it is read, so a swap mid-run moves it.
	Switched bool
	// Account is the cswap account number the home runs on, for a profile
	// or a home machine.toml names one for; 0 is not known.
	Account int
	// Err is why the home could not be read. It is listed, never skipped.
	Err error
}
