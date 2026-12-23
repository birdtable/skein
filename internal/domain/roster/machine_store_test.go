package roster

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/retain"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// readStore is machine.toml with body, as readMachine reads it.
func readStore(t *testing.T, body string) (Machine, error) {
	t.Helper()
	p := filepath.Join(isolate.TempDir(t), "machine.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return readMachine(p)
}

// Unset, [store] and [inbox] are retain's defaults: 30 days of detail, a
// sweep a day, a week of long notes; set, they are what is written.
//
// What it costs when this fails: a machine with no [store] keeps its detail
// for a span no one chose, or never sweeps.
func TestStoreSettingsDefaults(t *testing.T) {
	t.Parallel()
	c, err := readStore(t, "")
	if err != nil {
		t.Fatal(err)
	}
	if c.KeepDays() != 30 || c.SweepEvery() != 24*time.Hour || c.NoteKeepDays() != 7 {
		t.Errorf("unset: keep %d, every %s, notes %d", c.KeepDays(), c.SweepEvery(), c.NoteKeepDays())
	}
	if retain.DefaultKeepDays != 30 || retain.DefaultSweepEvery != 24*time.Hour || retain.DefaultNoteKeepDays != 7 {
		t.Errorf("the defaults moved: %d, %s, %d", retain.DefaultKeepDays, retain.DefaultSweepEvery, retain.DefaultNoteKeepDays)
	}
	c, err = readStore(t, "[store]\nkeep_days = 90\nsweep_every = \"6h\"\n[inbox]\nnote_keep_days = 2\n")
	if err != nil {
		t.Fatal(err)
	}
	if c.KeepDays() != 90 || c.SweepEvery() != 6*time.Hour || c.NoteKeepDays() != 2 {
		t.Errorf("set: keep %d, every %s, notes %d", c.KeepDays(), c.SweepEvery(), c.NoteKeepDays())
	}
}

// A keep_days under 0, or a sweep_every that is not an hour or more, is
// refused as the file is read, naming the key; keep_days = 0 keeps the
// detail for good, an age limit of none.
//
// What it costs when this fails: a negative keep_days sweeps every
// session's detail the day it ends, and no one wrote that; or 0, the
// operator's unlimited, is refused.
func TestKeepDaysInvalidIsConfigError(t *testing.T) {
	t.Parallel()
	if c, err := readStore(t, "[store]\nkeep_days = 0\nedge_ok_days = 0\n"); err != nil || c.KeepDays() != 0 {
		t.Errorf("keep_days = 0: %d, %v, want 0, kept for good", c.KeepDays(), err)
	}
	for body, want := range map[string]string{
		"[store]\nkeep_days = -1\n":        "machine.toml:2: store.keep_days is -1: a day or more is kept, or 0 for good",
		"[store]\nkeep_days = -3\n":        "store.keep_days is -3",
		"[store]\nsweep_every = \"5m\"\n":  `sweep_every "5m"`,
		"[store]\nsweep_every = \"day\"\n": `sweep_every "day"`,
		"[inbox]\nnote_keep_days = 0\n":    "inbox.note_keep_days is 0",
	} {
		if _, err := readStore(t, body); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want a refusal naming %s", body, err, want)
		}
	}
}

// A database's size limit is 256M for each fleet's and 512M for the
// machine's when unset, a size where set, none for "unlimited" or "0", and
// any other word is refused, naming the key.
//
// What it costs when this fails: a machine with no [store] lets its
// databases grow without bound, "unlimited" reads as a default, or a typo
// sets a limit no one chose.
func TestASizeLimitIsADefaultASizeOrUnlimited(t *testing.T) {
	t.Parallel()
	for body, want := range map[string][2]int64{
		"": {256 << 20, 512 << 20},
		"[store]\nmax_size = \"1G\"\nmachine_max_size = \"64M\"\n":      {1 << 30, 64 << 20},
		"[store]\nmax_size = \"unlimited\"\nmachine_max_size = \"0\"\n": {0, 0},
	} {
		c, err := readStore(t, body)
		if err != nil {
			t.Fatalf("%q: %v", body, err)
		}
		if fleet, machine := c.MaxBytes(); fleet != want[0] || machine != want[1] {
			t.Errorf("%q: fleet %d, machine %d, want %d and %d", body, fleet, machine, want[0], want[1])
		}
	}
	if _, err := readStore(t, "[store]\nmax_size = \"lots\"\n"); err == nil || !strings.Contains(err.Error(), "store.max_size") {
		t.Errorf("a size that is no size: %v, want refused naming store.max_size", err)
	}
}

// Each database's share is spec's defaults where [store] sets none, grown
// to fit its file (SizedShares; spec's Fit holds how), the threads, memory and machine_memory written where it does, and a thread
// count or a size check does not take is refused, naming the key: a share
// of no memory, of less than DuckDB holds a write's keys in, or of no
// thread.
//
// What it costs when this fails: the Engine's databases take a bound no one
// chose, a person's bound is not the one they run on, or a typo opens every
// database on a bound its writes can't fit.
func TestADatabasesShareIsADefaultOrWhatTheFileSays(t *testing.T) {
	t.Parallel()
	c, err := readStore(t, "")
	if err != nil {
		t.Fatal(err)
	}
	if fleet, mach := c.DatabaseShares(); fleet != spec.FleetShare() || mach != spec.MachineShare() {
		t.Errorf("unset: fleet %+v, machine %+v, want spec's defaults", fleet, mach)
	}
	if fleet, mach := c.SizedShares(267<<20, 465<<20); fleet.Memory != 534<<20 || mach.Memory != 930<<20 {
		t.Errorf("unset, a large fleet: fleet %+v, machine %+v, want twice each file", fleet, mach)
	}
	c, err = readStore(t, "[store]\nthreads = 2\nmemory = \"80M\"\nmachine_memory = \"64M\"\n")
	if err != nil {
		t.Fatal(err)
	}
	fleet, mach := c.DatabaseShares()
	if want := (spec.DatabaseShare{Threads: 2, Memory: 80 << 20}); fleet != want {
		t.Errorf("set: fleet %+v, want %+v", fleet, want)
	}
	if want := (spec.DatabaseShare{Threads: 2, Memory: 64 << 20}); mach != want {
		t.Errorf("set: machine %+v, want %+v", mach, want)
	}
	// a bound set stays as set, whatever the file's size
	if fleet, mach := c.SizedShares(400<<20, 900<<20); fleet.Memory != 80<<20 || mach.Memory != 64<<20 {
		t.Errorf("set, a large file: fleet %+v, machine %+v, want the bounds set", fleet, mach)
	}
	for body, want := range map[string]string{
		"[store]\nthreads = 0\n":            "store.threads is 0",
		"[store]\nthreads = 65\n":           "store.threads is 65",
		"[store]\nmemory = \"lots\"\n":      `store.memory "lots"`,
		"[store]\nmemory = \"32M\"\n":       `store.memory "32M"`,
		"[store]\nmemory = \"unlimited\"\n": `store.memory "unlimited"`,
		"[store]\nmachine_memory = \"0\"\n": `store.machine_memory "0"`,
	} {
		if _, err := readStore(t, body); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want a refusal naming %s", body, err, want)
		}
	}
}
