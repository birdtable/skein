package roster

// [store]: how long this machine's databases keep the detail of what a
// session did, how often the Engine sweeps them, and each database's share
// of the machine while the Engine holds it open; [inbox]: how long a
// long note's file is kept once delivered. The defaults are retain's.

import (
	"fmt"
	"time"

	"github.com/dustin/go-humanize"
	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/kernel/retain"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Store is [store]. KeepDays is how many days a database keeps a session's
// detail, a fleet's unless its skein.toml's [record] keep_days says
// otherwise; SweepEvery is how often the Engine sweeps, a duration of 1h or
// more. Unset, each is retain's default.
type Store struct {
	KeepDays   *int   `toml:"keep_days"`
	SweepEvery string `toml:"sweep_every"`
	// EdgeOKDays and EdgeFailedDays are how many days the machine's database
	// keeps the rows of skein's successful and failed outside calls, and a
	// fleet's unless its skein.toml's [record] says otherwise.
	EdgeOKDays     *int `toml:"edge_ok_days"`
	EdgeFailedDays *int `toml:"edge_failed_days"`
	// MaxSize and MachineMaxSize are how big each fleet's database and the
	// machine's may grow, a size like 256M; Unlimited, or "0", sets none.
	MaxSize        string `toml:"max_size"`
	MachineMaxSize string `toml:"machine_max_size"`
	// Threads, Memory and MachineMemory are each open database's share of
	// the machine, as DuckDB holds it to: the threads a statement runs on,
	// and the memory each fleet's database and the machine's may hold, a
	// size like 96M. Unset, spec's defaults.
	Threads       *int   `toml:"threads"`
	Memory        string `toml:"memory"`
	MachineMemory string `toml:"machine_memory"`
}

// MaxDatabaseThreads is the most threads [store] threads gives a database.
const MaxDatabaseThreads = 64

// DatabaseShares is [store] threads, memory and machine_memory as each
// fleet's database and the machine's run on, spec's defaults where one is
// unset or refused by check.
func (c Machine) DatabaseShares() (fleet, machine spec.DatabaseShare) {
	return c.SizedShares(0, 0)
}

// SizedShares is DatabaseShares for a fleet's database of fleetSize bytes on
// disk and the machine's of machineSize: a memory or machine_memory unset,
// or refused by check, is the default grown to fit its file (spec's Fit),
// and one set is as set.
func (c Machine) SizedShares(fleetSize, machineSize int64) (fleet, machine spec.DatabaseShare) {
	fleet, machine = spec.FleetShare(), spec.MachineShare()
	setFleet, setMachine := c.SetShares()
	if setFleet.Threads > 0 {
		fleet.Threads, machine.Threads = setFleet.Threads, setMachine.Threads
	}
	if setFleet.Memory > 0 {
		fleet.Memory = setFleet.Memory
	} else {
		fleet = fleet.Fit(fleetSize)
	}
	if setMachine.Memory > 0 {
		machine.Memory = setMachine.Memory
	} else {
		machine = machine.Fit(machineSize)
	}
	return fleet, machine
}

// SetShares is what [store] itself says of the two shares: 0 for a bound it
// leaves unset, or that check refuses.
func (c Machine) SetShares() (fleet, machine spec.DatabaseShare) {
	if n := c.Store.Threads; n != nil && *n >= 1 && *n <= MaxDatabaseThreads {
		fleet.Threads, machine.Threads = *n, *n
	}
	if b, err := ParseSize(c.Store.Memory); err == nil && b >= spec.MinDatabaseMemory {
		fleet.Memory = b
	}
	if b, err := ParseSize(c.Store.MachineMemory); err == nil && b >= spec.MinDatabaseMemory {
		machine.Memory = b
	}
	return fleet, machine
}

// MaxBytes is [store] max_size and machine_max_size in bytes, each retain's
// default where it is unset or not a size; 0 is no limit.
func (c Machine) MaxBytes() (fleet, machine int64) {
	return sizeOr(c.Store.MaxSize, retain.DefaultFleetMaxBytes), sizeOr(c.Store.MachineMaxSize, retain.DefaultMachineMaxBytes)
}

// KeepingRule is [store] read back for check: how long and how big each
// database may keep, Unlimited where a limit is off.
func (c Machine) KeepingRule() string {
	fleet, mach := c.MaxBytes()
	ok, failed := c.EdgeDays()
	return fmt.Sprintf("store  a fleet's database: detail %s, up to %s; the machine's: calls %s (failed %s), up to %s",
		keptFor(c.KeepDays()), keptUpTo(fleet), keptFor(ok), keptFor(failed), keptUpTo(mach))
}

// keptFor is an age limit of n days, Unlimited for retain.Forever.
func keptFor(n int) string {
	if n == retain.Forever {
		return Unlimited
	}
	return english.Plural(n, "day", "days")
}

// keptUpTo is a size limit of n bytes, Unlimited for 0.
func keptUpTo(n int64) string {
	if n <= 0 {
		return Unlimited
	}
	return humanize.IBytes(uint64(n))
}

// Unlimited is the value of a size limit that sets none.
const Unlimited = "unlimited"

// sizeOr is s in bytes, 0 for Unlimited, or def where s is unset or not a
// size.
func sizeOr(s string, def int64) int64 {
	switch s {
	case "":
		return def
	case Unlimited:
		return 0
	}
	n, err := ParseSize(s)
	if err != nil {
		return def
	}
	return n
}

// EdgeDays is [store] edge_ok_days and edge_failed_days, each retain's
// default where it is unset.
func (c Machine) EdgeDays() (ok, failed int) {
	return retain.Days(c.Store.EdgeOKDays, retain.DefaultEdgeOKDays), retain.Days(c.Store.EdgeFailedDays, retain.DefaultEdgeFailedDays)
}

// Inbox is [inbox]. NoteKeepDays is how many days a long note's file is
// kept after its delivery; unset, retain.DefaultNoteKeepDays.
type Inbox struct {
	NoteKeepDays *int `toml:"note_keep_days"`
}

// KeepDays is [store] keep_days, or retain.DefaultKeepDays where it is unset.
func (c Machine) KeepDays() int { return retain.Days(c.Store.KeepDays, retain.DefaultKeepDays) }

// NoteKeepDays is [inbox] note_keep_days, or retain.DefaultNoteKeepDays
// where it is unset.
func (c Machine) NoteKeepDays() int {
	return retain.Days(c.Inbox.NoteKeepDays, retain.DefaultNoteKeepDays)
}

// SweepEvery is [store] sweep_every, or retain.DefaultSweepEvery where it is
// unset or not one check takes.
func (c Machine) SweepEvery() time.Duration {
	d, err := retain.SweepEvery(c.Store.SweepEvery, retain.DefaultSweepEvery)
	if err != nil {
		return retain.DefaultSweepEvery
	}
	return d
}

// checkStore is what is wrong with [store] and [inbox], nil for none.
func (c Machine) checkStore() []error {
	var errs []error
	if n := c.Store.KeepDays; n != nil {
		if err := retain.CheckKeep("store.keep_days", *n); err != nil {
			errs = append(errs, err)
		}
	}
	for key, n := range map[string]*int{"store.edge_ok_days": c.Store.EdgeOKDays, "store.edge_failed_days": c.Store.EdgeFailedDays} {
		if n != nil {
			if err := retain.CheckKeep(key, *n); err != nil {
				errs = append(errs, err)
			}
		}
	}
	if _, err := retain.SweepEvery(c.Store.SweepEvery, retain.DefaultSweepEvery); err != nil {
		errs = append(errs, err)
	}
	for key, s := range map[string]string{"store.max_size": c.Store.MaxSize, "store.machine_max_size": c.Store.MachineMaxSize} {
		if _, err := ParseSize(s); s != "" && s != Unlimited && err != nil {
			errs = append(errs, fmt.Errorf("%s: %w, or %q", key, err, Unlimited))
		}
	}
	errs = append(errs, c.checkShares()...)
	if n := c.Inbox.NoteKeepDays; n != nil {
		if err := retain.CheckDays("inbox.note_keep_days", *n); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// checkShares is what is wrong with [store] threads, memory and
// machine_memory, nil for none.
func (c Machine) checkShares() []error {
	var errs []error
	if n := c.Store.Threads; n != nil && (*n < 1 || *n > MaxDatabaseThreads) {
		errs = append(errs, fmt.Errorf("store.threads is %d, and a database runs on 1 to %d", *n, MaxDatabaseThreads))
	}
	for _, k := range []struct{ key, v string }{{"store.memory", c.Store.Memory}, {"store.machine_memory", c.Store.MachineMemory}} {
		if k.v == "" {
			continue
		}
		if b, err := ParseSize(k.v); err != nil || b < spec.MinDatabaseMemory {
			errs = append(errs, fmt.Errorf("%s %q is not a size of %s or more, like 96M", k.key, k.v, humanize.IBytes(spec.MinDatabaseMemory)))
		}
	}
	return errs
}
