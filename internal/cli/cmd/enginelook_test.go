package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

type engineLooks struct {
	run  spec.EngineOwnRun
	ks   []spec.Keeping
	err  error
	kerr error
	jobs []spec.JobState // one idle writer where nil
}

func (l engineLooks) OwnRun(context.Context) (spec.EngineOwnRun, error) { return l.run, l.err }
func (l engineLooks) Keeping(context.Context) ([]spec.Keeping, error)   { return l.ks, l.kerr }
func (l engineLooks) Jobs(context.Context) (spec.EngineJobs, error) {
	if l.jobs != nil {
		return spec.EngineJobs{Jobs: l.jobs}, nil
	}
	return spec.EngineJobs{Jobs: []spec.JobState{{Name: "writer"}}}, nil
}

// skein engine prints since when the Engine runs, each fleet's count line
// and no word of keeping it, and unread for what it could not read, never 0; with the Engine
// down it prints one line and ends not ready (4).
//
// What it costs when this fails: a person can't tell what runs, or that a
// queue stopped, or reads a missing number as none.
func TestEngineLookRun(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineLooks and the clock
	now := time.Date(2026, 12, 10, 13, 5, 0, 0, time.Local)
	swap(t, &engineLookClock, func() time.Time { return now })
	swap(t, &loginServiceHere, false) // no login service: start at login is off, whatever system this is
	swap(t, &countFleet, func(_ context.Context, _ paths.Dirs, name string) (contract.Count, error) {
		if name == "ops" {
			return contract.Count{}, errors.New("its file does not open: ops.toml")
		}
		return contract.Count{Running: 2, NeedsYou: 1, Queued: 3}, nil
	})
	d := paths.Dirs{State: isolate.TempDir(t)}
	last := now.Add(-4 * time.Second)
	held := now.Add(-time.Hour)
	run := spec.EngineOwnRun{StartedAt: time.Date(2026, 12, 10, 13, 2, 0, 0, time.Local)}
	ks := []spec.Keeping{
		{Fleet: "acme", State: spec.KeepingKept, Since: held, LastRound: &last},
		{Fleet: "ops", State: spec.KeepingKept, Since: held},
		{Fleet: "rules", State: spec.KeepingHeld, Since: time.Date(2026, 12, 10, 13, 2, 0, 0, time.Local), Ends: 5},
	}
	for _, c := range []struct {
		name string
		l    engineLooks
		json bool
		code int
		want []string
		not  []string
	}{
		{"block", engineLooks{run: run, ks: ks}, false, 0, []string{
			"Skein Engine   up since 13:02 · started by hand\n\n", "p99 unread: the Engine has answered no hook call yet · this page in 0 ms", "Start at login: off", "acme     2 running (1 needs you) · 3 queued", "ops      unread: its file does not open: ops.toml",
			"rules    2 running (1 needs you) · 3 queued · its queue stopped at 13:02, after its loop ended 5 times (see engine.log); skein fleet start starts it again", "  this computer\n    Saves changes      idle\n", "Waiting", "Hook answers", "p99 unread"}, []string{"keep", "Keep", "kept"}},
		{"fleets unread", engineLooks{run: run, kerr: errors.New("no answer in 1 s")}, false, 0, []string{"unread: no answer in 1 s"}, []string{"Fleets\n  none"}},
		{"json", engineLooks{run: run, ks: ks}, true, 0, []string{`"answer_ms": 0`, `"start_at_login": false`, `"last_round_s": 4`, `"running": 2`, `"queued": 3`, `"hook_p99_ms": null`}, nil},
		{"down", engineLooks{err: spec.ErrEngineDown}, false, 4, []string{"Skein Engine isn't running. Start it: skein engine start"}, []string{"since"}},
	} {
		swap(t, &EngineLooks, func(string) spec.EngineLook { return c.l })
		said, code := capture(t, func() int { return EngineLookRun(t.Context(), d, c.json) })
		if code != c.code {
			t.Errorf("%s: exit %d, want %d:\n%s", c.name, code, c.code, said)
		}
		for _, w := range c.want {
			if !strings.Contains(said, w) {
				t.Errorf("%s: missing %q:\n%s", c.name, w, said)
			}
		}
		for _, w := range c.not {
			if strings.Contains(said, w) {
				t.Errorf("%s: has %q:\n%s", c.name, w, said)
			}
		}
	}
}

// skein engine says how long a working agent goes unheard before it is
// read and how often the events are audited, and that either is off where
// machine.toml turns it off.
//
// What it costs when this fails: a person can't tell why a hung agent was
// not read, or takes a count of no audit for a count of no miss.
func TestTheEngineSaysItsSilenceReadAndItsAudit(t *testing.T) {
	t.Parallel()
	for body, want := range map[string][2]string{
		"":                                   {"a working agent unheard for 2m0s is read: engine.silence_read", "every 6h0m0s while a session lives"},
		"[engine]\nsilence_read = \"off\"\n": {"off: engine.silence_read in machine.toml", "every 6h0m0s"},
		"[engine]\naudit_read = \"off\"\n":   {"a working agent unheard for 2m0s", "off: engine.audit_read in machine.toml"},
	} {
		d := paths.Dirs{Config: isolate.TempDir(t)}
		file, err := machine.ConfigPath(d)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := [2]string{silenceWords(d), auditReadWords(d)}; !strings.HasPrefix(got[0], want[0]) || !strings.HasPrefix(got[1], want[1]) {
			t.Errorf("%q: %q, want %q", body, got, want)
		}
	}
}
