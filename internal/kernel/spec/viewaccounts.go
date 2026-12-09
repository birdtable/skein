package spec

// The account switcher and an agent's binding, as the view's reader asks for
// them, so the reader imports neither.

import (
	"context"
	"errors"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// ErrNoSwitcher is a machine with no account switcher: read, and none there.
var ErrNoSwitcher = errors.New("no account switcher")

// A SwitcherWindow is one model-scoped weekly window of an account.
type SwitcherWindow struct {
	Name  string
	Pct   *float64
	Reset *time.Time
}

// A SwitcherRow is one account as the switcher last read it, by its label,
// never its email. A field it did not read is nil, never 0.
type SwitcherRow struct {
	Label                           string
	SessionPct, WeekPct             *float64
	SessionReset, WeekReset, ReadAt *time.Time
	Active                          bool
	// Why says what was not read for this account, "" when all of it was.
	Why       string
	Scoped    []SwitcherWindow
	ScopedWhy string
}

// A SwitcherSight is one reading of the account switcher.
type SwitcherSight struct {
	Rows []SwitcherRow
	// SwitchPct is where the switcher moves on, nil when not read.
	SwitchPct *float64
	// Unread is what could not be read, file by file.
	Unread []string
	// Why is the reading's error without the path it names, "" with none.
	Why string
	// OfHome is the label of the account h runs on now, and OfFolder of the
	// one a session runs on by the folder its record is in, claudeHome being
	// the home the switcher rewrites. False is unread. A reading that failed
	// may leave both nil.
	OfHome   func(h ConfigHome) (string, bool)
	OfFolder func(sessions, claudeHome string) (string, bool)
}

// An ExtraHome is one config home machine.toml names.
type ExtraHome struct{ Label, Dir, Account string }

// ViewAccounts is the account switcher as the view reads it.
type ViewAccounts struct {
	// Dir is the switcher's folder on this machine.
	Dir func() (string, error)
	// Read reads the switcher at dir.
	Read func(dir string) (SwitcherSight, error)
	// Homes are the machine's config homes: the switcher's at dir, those
	// extra names, and def, the runtime's own.
	Homes func(d paths.Dirs, dir string, extra []ExtraHome, def Home) []ConfigHome
}

// A BindingRead is the binding of project's agent under d.
type BindingRead func(ctx context.Context, d paths.Dirs, project, agent string) (Binding, error)

var accountsSeat, bindingSeat seat //nolint:gochecknoglobals // the build's wiring seams, as WiredEvents's; cmd/skein's init fills them

// RegisterViewAccounts wires v as the build's switcher for the view, and
// returns a function that puts back what was wired before.
func RegisterViewAccounts(v ViewAccounts) (restore func()) { return accountsSeat.put(v) }

// WiredViewAccounts is the wired switcher, or ErrNotRegistered.
func WiredViewAccounts() (ViewAccounts, error) {
	return seated[ViewAccounts](&accountsSeat, "the account switcher")
}

// RegisterBindingRead wires r as the build's reader of bindings, and returns
// a function that puts back what was wired before.
func RegisterBindingRead(r BindingRead) (restore func()) { return bindingSeat.put(r) }

// WiredBindingRead is the wired reader of bindings, or ErrNotRegistered.
func WiredBindingRead() (BindingRead, error) {
	return seated[BindingRead](&bindingSeat, "the reader of an agent's binding")
}
