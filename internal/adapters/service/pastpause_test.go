package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// noted are steps that note what they do in did, over a unit that reads as j.
func noted(j spec.ServiceJob, unread, stops error, did *[]string) unitSteps {
	return unitSteps{
		state: func() (spec.ServiceJob, error) { return j, unread },
		stop:  func() error { *did = append(*did, "stop"); return stops },
		start: func() error { *did = append(*did, "start"); return nil },
	}
}

// A start goes past the unit's pause: a unit that waits to be run again is
// stopped before it is started, and one that has no process after its start
// was taken is unloaded and loaded again. A unit that runs, one that can't be
// read, and one with no file to load again are never unloaded.
//
// What it costs when this fails: a person who restarts the Engine waits a
// minute for nothing, or a start ends an Engine that runs.
func TestAStartGoesPastTheUnitsPause(t *testing.T) {
	t.Parallel()
	const file = "the unit's file"
	unread, no := errors.New("unread"), errors.New("no")
	held := spec.ServiceJob{Installed: true, Enabled: true, Path: file, Phase: spec.PhaseStopped}
	with := func(change func(*spec.ServiceJob)) spec.ServiceJob { j := held; change(&j); return j }
	for name, c := range map[string]struct {
		job           spec.ServiceJob
		unread, stops error
		now, again    []string
	}{
		"no process":            {job: held, now: []string{"start"}, again: []string{"stop", "start"}},
		"its last run failed":   {job: with(func(j *spec.ServiceJob) { j.Phase = spec.PhaseFailed }), now: []string{"start"}, again: []string{"stop", "start"}},
		"waits to be run again": {job: with(func(j *spec.ServiceJob) { j.Phase = spec.PhaseUnknown }), now: []string{"stop", "start"}, again: []string{"stop", "start"}},
		"it runs":               {job: with(func(j *spec.ServiceJob) { j.Phase, j.PID = spec.PhaseRunning, 42 }), now: []string{"start"}},
		"it can't be read":      {job: held, unread: unread, now: []string{"start"}},
		"it is not loaded":      {job: with(func(j *spec.ServiceJob) { j.Installed = false }), now: []string{"start"}},
		"loaded from elsewhere": {job: with(func(j *spec.ServiceJob) { j.Path = "another file" }), now: []string{"start"}},
		"not started at login":  {job: with(func(j *spec.ServiceJob) { j.Enabled = false }), now: []string{"start"}},
		"it can't be unloaded":  {job: held, stops: no, now: []string{"start"}, again: []string{"stop"}},
	} {
		var now, again []string
		if err := noted(c.job, c.unread, c.stops, &now).startNow(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if err := noted(c.job, c.unread, c.stops, &again).loadAgain(file); err != nil {
			t.Errorf("%s, taken: %v", name, err)
		}
		if !slices.Equal(now, c.now) || !slices.Equal(again, c.again) {
			t.Errorf("%s: a start did %v and one that was taken %v, want %v and %v", name, now, again, c.now, c.again)
		}
	}
}

// On macOS a start and a restart that launchd holds back load the unit's
// plist again, and it runs; one that runs at once is not loaded again.
//
// What it costs when this fails: skein engine restart waits a minute for
// launchd, or unloads an Engine that has just come up.
func TestAStartThatLaunchdHoldsBackIsLoadedAgain(t *testing.T) { //nolint:paralleltest // serial: fakeLaunchctl sets the environment
	drives(t, spec.ManagerLaunchd)
	ctx := context.Background()
	dir := fakeLaunchctl(t)
	h := New()
	u := acmeUnit(t, h)
	if err := h.Install(ctx, u); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "calls.log")
	for _, held := range []string{"", "1"} {
		t.Setenv("SKEIN_FAKE_LAUNCHCTL_PAUSED", held)
		for name, do := range map[string]func(context.Context, string) error{"start": h.Start, "restart": h.Restart} {
			before, _ := os.ReadFile(log)
			if err := do(ctx, u.Label); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if j, err := h.State(ctx, u.Label); err != nil || j.PID == 0 {
				t.Errorf("held back %q, after a %s: %+v (%v), want it running", held, name, j, err)
			}
			all, _ := os.ReadFile(log)
			if calls := string(all[len(before):]); strings.Contains(calls, "bootout ") != (held != "") {
				t.Errorf("held back %q, the calls of a %s:\n%s", held, name, calls)
			}
		}
	}
}

// On Linux a start of a unit that waits to be run again stops it first, as
// systemd would hold the start back until the wait is over.
//
// What it costs when this fails: skein engine start waits for systemctl
// until it is given up on, and says the Engine could not be started.
func TestAStartOfAUnitSystemdWaitsToRunAgainStopsItFirst(t *testing.T) { //nolint:paralleltest // serial: fakeSystemctl sets the environment
	drives(t, spec.ManagerSystemd)
	dir := fakeSystemctl(t)
	ctx := context.Background()
	h := New()
	u := acmeUnit(t, h)
	if err := h.Install(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "units", u.Label), []byte("enabled activating 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.Start(ctx, u.Label); err != nil {
		t.Fatal(err)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls.log"))
	stop, start := strings.LastIndex(string(calls), "--user stop "+u.Label), strings.LastIndex(string(calls), "--user start "+u.Label)
	if stop < 0 || start < stop {
		t.Errorf("want a stop, then a start:\n%s", calls)
	}
}
