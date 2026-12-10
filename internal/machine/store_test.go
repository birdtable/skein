package machine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/retain"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// readStore is machine.toml with body, as ReadConfig reads it.
func readStore(t *testing.T, body string) (Config, error) {
	t.Helper()
	p := filepath.Join(isolate.TempDir(t), "machine.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return ReadConfig(p)
}

// Unset, [store] and [inbox] are retain's defaults: 400 days of detail, a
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
	if c.KeepDays() != 400 || c.SweepEvery() != 24*time.Hour || c.NoteKeepDays() != 7 {
		t.Errorf("unset: keep %d, every %s, notes %d", c.KeepDays(), c.SweepEvery(), c.NoteKeepDays())
	}
	if retain.DefaultKeepDays != 400 || retain.DefaultSweepEvery != 24*time.Hour || retain.DefaultNoteKeepDays != 7 {
		t.Errorf("the defaults moved: %d, %s, %d", retain.DefaultKeepDays, retain.DefaultSweepEvery, retain.DefaultNoteKeepDays)
	}
	c, err = readStore(t, "[store]\nkeep_days = 30\nsweep_every = \"6h\"\n[inbox]\nnote_keep_days = 2\n")
	if err != nil {
		t.Fatal(err)
	}
	if c.KeepDays() != 30 || c.SweepEvery() != 6*time.Hour || c.NoteKeepDays() != 2 {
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
		"[store]\nkeep_days = -1\n":        "store.keep_days is -1",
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
