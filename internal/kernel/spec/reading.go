package spec

import "time"

// An AccountReading is the account a start would run on, as its switcher
// last read it, and the accounts it could move to: the
// accounts adapter reads it, and R4's account guard decides.
type AccountReading struct {
	// NoSwitcher is a machine with no switcher: nothing read, nothing set.
	NoSwitcher bool
	// Unmanaged labels a config home the switcher does not manage.
	Unmanaged string
	// Switched is whether the switcher can move a start off this account: a
	// pinned start stays on its own.
	Switched bool
	Use      AccountUse
	// Others are the accounts the switcher could move it to (read only, R6).
	Others []AccountUse
}

// An Account is the home a start runs in and the account that home runs on,
// chosen once for the start from the roster's value (account.Match). It
// names the home by its label and holds no folder: the adapter that starts
// the session turns the label into one.
type Account struct {
	// Home is the home's label.
	Home string
	// Label is the account's label, "" when it is unread (R5): a home the
	// switcher does not manage, a home that could not be read, or a
	// switcher with no account active.
	Label string
	// Switched is a home whose login the switcher rewrites, so a swap
	// before the start moves its account.
	Switched bool
}

// An AccountUse is one account's usage as its switcher last read it (nil: unread).
type AccountUse struct {
	Label, Why              string
	ReadAt                  *time.Time
	SessionPct, WeekPct     *float64
	SessionReset, WeekReset *time.Time
	// NoSession is a read account with no five-hour window (SessionPct nil).
	NoSession bool
	// Scoped are the account's model-scoped weekly windows, by name, and
	// ScopedWhy why they could not be read: then Scoped is nil, and the
	// all-models windows above are still read.
	Scoped    []ScopedUse
	ScopedWhy string
}

// A ScopedUse is one model-scoped weekly window, by the name the switcher
// gives it. Pct and Reset are nil where the reading did not hold them, so
// an unread window is never 0 (R5).
type ScopedUse struct {
	Name  string
	Pct   *float64
	Reset *time.Time
}

// A Size is a size machine.toml writes, "6G", and its bytes; OK is false
// for one that does not parse, whose Bytes are 0.
type Size struct {
	Text  string
	Bytes int64
	OK    bool
}

// A Pressure is a memory pressure word, "warn" or the OS's "elevated", and
// its level, mildest 0, -1 for a word that names none.
type Pressure struct {
	Word  string
	Level int
}

// MemoryLimits is machine.toml's [memory] as the memory guard is handed it,
// each key as written and as read: "" is a key not set.
type MemoryLimits struct {
	Pressure                      Pressure
	SwapUsed, Available, PerStart Size
}

// A MemoryReading is the machine's memory as the OS said it: nil, or no
// Word, where it said nothing.
type MemoryReading struct {
	Available, Swap *int64
	// Inactive is MachineInfo's: the pages Available leaves out that the
	// kernel takes back before its pressure rises, nil where it gives none.
	Inactive *int64
	Pressure Pressure
}

// Reclaims is whether r's Available leaves out memory the system takes
// back before its pressure rises, and the pressure reads normal: macOS
// gives its inactive pages apart from Available and raises its pressure
// level once it can't take them back. Where the system gives no inactive
// figure, Linux's MemAvailable among them, Available already counts what
// it takes back.
func (r MemoryReading) Reclaims() bool {
	return r.Inactive != nil && r.Pressure.Word != "" && r.Pressure.Level == PressureLevel(PressureNormal)
}

// Free is what a program may take before the pressure rises: Available, and
// Inactive with it where the system takes that back (Reclaims). nil where
// Available was not read.
func (r MemoryReading) Free() *int64 {
	if r.Available == nil || !r.Reclaims() {
		return r.Available
	}
	n := *r.Available + *r.Inactive
	return &n
}

// DiskLimits is machine.toml's [disk] as the disk guard is handed it:
// the floor the free space must stay above, and whether it is
// skein's default, which machine.toml did not set.
type DiskLimits struct {
	Available Size
	Default   bool
}

// A VolumeReading is what holds a folder: Local is Yes for a disk of this
// machine's, No for a network, FUSE or sync provider's file system, whose locks
// may not hold, and Unread, with Why, where the system did not say or named one
// nobody could place. Type is the system's own name for the file system: it is
// for a person to read, and decides nothing.
type VolumeReading struct {
	Local Tri
	Type  string
	Why   string
}

// A DiskReading is the free space of the volume skein's agents' folders are
// on, as the OS said it: Free nil where it said nothing, and Unread why.
type DiskReading struct {
	Path   string
	Free   *int64
	Unread string
}

// A ManagerReading is whether the system's own service manager runs, and, where it
// does, whether it runs for this account too, whose units start at login. No is a
// plain no, and Unread one that could not be asked, which is never a no. Why is what
// was seen where an answer is not Yes, on one line, for a person to read. Account is
// asked only where System is Yes, and Unread otherwise.
type ManagerReading struct {
	System, Account Tri
	Why             string
}
