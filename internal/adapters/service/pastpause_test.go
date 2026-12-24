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
		plain: func() error { *did = append(*did, "plain"); return nil },
	}
}

// A start that finds no process and every restart is a stop, then a start. A
// unit that runs is not ended by a start, and one that a stop would lose, or
// that can't be read, is left to its manager's own start or restart. A stop
// that failed starts nothing.
//
// What it costs when this fails: a person who restarts the Engine waits a
// minute for nothing, a start ends an Engine that runs, or a restart drops
// the unit and leaves the Engine down.
func TestAUnitIsStoppedThenStarted(t *testing.T) {
	t.Parallel()
	const file = "the unit's file"
	unread, no := errors.New("unread"), errors.New("no")
	held := spec.ServiceJob{Installed: true, Enabled: true, Path: file, Phase: spec.PhaseStopped}
	with := func(change func(*spec.ServiceJob)) spec.ServiceJob { j := held; change(&j); return j }
	afresh, plain := []string{"stop", "start"}, []string{"plain"}
	for name, c := range map[string]struct {
		job            spec.ServiceJob
		unread, stops  error
		start, restart []string
	}{
		"no process":            {job: held, start: afresh, restart: afresh},
		"its last run failed":   {job: with(func(j *spec.ServiceJob) { j.Phase = spec.PhaseFailed }), start: afresh, restart: afresh},
		"waits to be run again": {job: with(func(j *spec.ServiceJob) { j.Phase, j.Enabled = spec.PhaseUnknown, false }), start: afresh, restart: afresh},
		"it runs":               {job: with(func(j *spec.ServiceJob) { j.Phase, j.PID = spec.PhaseRunning, 42 }), start: plain, restart: afresh},
		"it can't be read":      {job: held, unread: unread, start: plain, restart: plain},
		"it is not loaded":      {job: with(func(j *spec.ServiceJob) { j.Installed = false }), start: plain, restart: plain},
		"loaded from elsewhere": {job: with(func(j *spec.ServiceJob) { j.Path = "another file" }), start: plain, restart: plain},
		"not started at login":  {job: with(func(j *spec.ServiceJob) { j.Enabled = false }), start: plain, restart: plain},
		"it can't be stopped":   {job: held, stops: no, start: []string{"stop"}, restart: []string{"stop"}},
	} {
		for ends, want := range map[bool][]string{false: c.start, true: c.restart} {
			var did []string
			if err := noted(c.job, c.unread, c.stops, &did).run(file, ends); !errors.Is(err, c.stops) {
				t.Errorf("%s, a restart %v: %v, want %v", name, ends, err, c.stops)
			}
			if !slices.Equal(did, want) {
				t.Errorf("%s, a restart %v did %v, want %v", name, ends, did, want)
			}
		}
	}
}

// On macOS a start and a restart that launchd would hold back unload the
// unit and load it from its plist, never asking launchd to run it while its
// pause lasts, and it runs.
//
// What it costs when this fails: skein engine restart within a minute of the
// Engine's start leaves it down for the rest of that minute.
func TestAUnitLaunchdHoldsBackRunsAtOnce(t *testing.T) { //nolint:paralleltest // serial: fakeLaunchctl sets the environment
	drives(t, spec.ManagerLaunchd)
	ctx := context.Background()
	dir := fakeLaunchctl(t)
	h := New()
	u := acmeUnit(t, h)
	if err := h.Install(ctx, u); err != nil {
		t.Fatal(err)
	}
	path, err := h.UnitFile(u.Label)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_FAKE_LAUNCHCTL_PAUSED", "1")
	log := filepath.Join(dir, "calls.log")
	for name, do := range map[string]func(context.Context, string) error{"start": h.Start, "restart": h.Restart} {
		if err := os.WriteFile(filepath.Join(dir, "jobs", u.Label), []byte(path+"\n0\n"), 0o600); err != nil { // loaded, its program ended
			t.Fatal(err)
		}
		before, _ := os.ReadFile(log)
		if err := do(ctx, u.Label); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if j, err := h.State(ctx, u.Label); err != nil || j.PID == 0 {
			t.Errorf("after a %s: %+v (%v), want it running", name, j, err)
		}
		all, _ := os.ReadFile(log)
		calls := string(all[len(before):])
		out, kick := strings.Index(calls, "bootout "), strings.Index(calls, "kickstart ")
		if out < 0 || kick >= 0 && kick < out {
			t.Errorf("a %s asked launchd to run a unit it holds back:\n%s", name, calls)
		}
	}
}

// A command interrupted once it has stopped the unit still starts it.
//
// What it costs when this fails: a ^C in skein engine restart leaves the
// Engine stopped, and nothing starts it.
func TestARestartInterruptedAfterItsStopStillStarts(t *testing.T) { //nolint:paralleltest // serial: fakeSystemctl sets the environment
	drives(t, spec.ManagerSystemd)
	fakeSystemctl(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := New()
	u := acmeUnit(t, h)
	if err := h.Install(ctx, u); err != nil {
		t.Fatal(err)
	}
	tool := h.Run
	h.Run = func(ctx context.Context, argv []string) ([]byte, int, error) {
		if slices.Contains(argv, "stop") {
			cancel()
		}
		return tool(ctx, argv)
	}
	if err := h.Restart(ctx, u.Label); err != nil {
		t.Fatal(err)
	}
	if j, err := h.State(context.Background(), u.Label); err != nil || j.PID == 0 {
		t.Errorf("after the restart: %+v (%v), want it running", j, err)
	}
	if ctx.Err() == nil {
		t.Error("the restart never stopped the unit")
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
