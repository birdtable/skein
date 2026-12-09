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

// A keep_days under a day, or a sweep_every that is not an hour or more, is
// refused as the file is read, naming the key.
//
// What it costs when this fails: keep_days = 0 sweeps every session's detail
// the day it ends, and no one wrote that.
func TestKeepDaysInvalidIsConfigError(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"[store]\nkeep_days = 0\n":         "store.keep_days is 0",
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
