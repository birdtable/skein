package retain

// The store's own retention: how long a database keeps the detail of what a
// session did, how often the Engine sweeps it, and how long an agent's long
// note is kept once delivered. Each default lives here, and machine.toml's
// [store] and [inbox] and skein.toml's [record] read them.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

// The store's defaults.
const (
	// DefaultKeepDays is how many days a database keeps a session's detail
	// (schema/record's class detail) where keep_days is unset. Its totals
	// and the facts are kept for good, so a month of detail is what a
	// person reads back; 400 days held a 30-agent fleet's file at its size
	// limit.
	DefaultKeepDays = 30
	// DefaultSweepEvery is how often the Engine sweeps each database where
	// [store] sweep_every is unset.
	DefaultSweepEvery = 24 * time.Hour
	// DefaultNoteKeepDays is how many days a long note's file is kept after
	// its delivery where [inbox] note_keep_days is unset.
	DefaultNoteKeepDays = 7
	// DefaultEdgeOKDays is how many days a database keeps the rows of
	// skein's successful outside calls, and DefaultEdgeFailedDays its failed
	// ones', before a day of them is rolled up into its sums and deleted;
	// the sums are kept for good.
	DefaultEdgeOKDays     = 2
	DefaultEdgeFailedDays = 30
	// DefaultFleetMaxBytes and DefaultMachineMaxBytes are how big a fleet's
	// database and the machine's may grow before the sweep deletes their
	// oldest rows, where [store] max_size and machine_max_size are unset:
	// a fleet's holds about a week of a 30-agent fleet's detail, and the
	// machine's a few days of skein's outside calls at their summed rate.
	DefaultFleetMaxBytes   = 256 << 20
	DefaultMachineMaxBytes = 512 << 20
)

// CheckDays is what is wrong with a count of days a setting names: nil for 1
// or more.
func CheckDays(key string, n int) error {
	if n < 1 {
		return fmt.Errorf("%s is %d, and a day or more is kept", key, n)
	}
	return nil
}

// CheckKeep is what is wrong with how many days a database keeps a kind of
// row: nil for 1 or more, and for Forever, which keeps them for good.
func CheckKeep(key string, n int) error {
	if n < Forever {
		return fmt.Errorf("%s is %d: a day or more is kept, or %d for good", key, n, Forever)
	}
	return nil
}

// Forever is the count of days that keeps rows for good: an age limit of
// none.
const Forever = 0

// Days is n, or def where n is unset.
func Days(n *int, def int) int {
	if n == nil {
		return def
	}
	return *n
}

// SweepEvery is a sweep_every as a duration: def where it is "", and an
// error for one that is not a duration of an hour or more.
func SweepEvery(s string, def time.Duration) (time.Duration, error) {
	if s == "" {
		return def, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < time.Hour {
		return 0, fmt.Errorf("sweep_every %q is not a duration of 1h or more, such as 24h", s)
	}
	return d, nil
}

// Version is a config file's version as a sweep's ledger line names it:
// the first 12 hex digits of its bytes' sha256.
func Version(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:6])
}
