package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// drives skips a test of m's verbs or units where go-proc/service drives
// another manager: it renders and runs the one here alone.
func drives(t *testing.T, m spec.ServiceManager) {
	t.Helper()
	if here := manager(); here != m {
		t.Skipf("go-proc/service drives %q here, not %s", here, m) //nolint:forbidigo // tests.admission.5: a unit of another system is neither rendered nor run here
	}
}

// manages skips where go-proc/service drives no login service: there is no
// unit there, nor a folder of them.
func manages(t *testing.T) {
	t.Helper()
	if manager() == spec.ManagerNone {
		t.Skip("skein drives no login service here") //nolint:forbidigo // tests.admission.5: there is no unit here to read or write
	}
}

// printed is a Host whose launchctl print answers with the fixture name,
// and every other call 0.
func printed(t *testing.T, name string) Host {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return Host{Run: func(_ context.Context, argv []string) ([]byte, int, error) {
		if slices.Contains(argv, "print") {
			return b, 0, nil
		}
		return nil, 0, nil
	}}
}

// Against launchctl print as macOS printed it (29 Oct, the
// path masked): a running watch is running with its pid, though the last
// exit reason a refused spawn left stays in the print. skein decides on the
// phase and never on the word CODESIGNING. Nothing loaded is not installed.
//
// What it costs when this fails: doctor warns of a refusal on a watch that
// runs, and up runs it again.
func TestLaunchctlPrintOfARunningWatchReadsAsRunning(t *testing.T) {
	t.Parallel()
	drives(t, spec.ManagerLaunchd)
	ctx := context.Background()
	j, err := printed(t, "launchctl-print-running.txt").State(ctx, "dev.skein.acme")
	if err != nil || !j.Installed || j.Phase != spec.PhaseRunning || j.PID != 41448 || j.Path != "/Users/someone/Library/LaunchAgents/dev.skein.acme.plist" {
		t.Errorf("running: %+v %v", j, err)
	}
	gone := Host{Run: func(context.Context, []string) ([]byte, int, error) {
		return []byte("Could not find service"), 113, nil
	}}
	if j, err := gone.State(ctx, "dev.skein.acme"); err != nil || j != (spec.ServiceJob{}) {
		t.Errorf("nothing loaded: %+v %v", j, err)
	}
}

// The spawn code signing refused, spawn scheduled with no
// pid, is failed, with launchd's reason for showing.
//
// What it costs when this fails: a refused watch reads as running, and
// doctor says nothing while the fleet has no watch.
func TestLaunchctlPrintOfARefusedSpawnReadsAsCodeSigned(t *testing.T) {
	t.Parallel()
	drives(t, spec.ManagerLaunchd)
	j, err := printed(t, "launchctl-print-refused.txt").State(context.Background(), "dev.skein.acme")
	if err != nil || !j.Installed || j.Phase != spec.PhaseFailed || j.PID != 0 || j.Reason != "OS_REASON_CODESIGNING" {
		t.Errorf("refused: %+v %v", j, err)
	}
}

// Up's install, a restart and down's removal, through the fake
// launchctl behind go-proc/service's runner: the plist is written where
// launchd reads it and bootstrapped, a restart whose -k spawn code signing
// refused is kickstarted once more without -k, and the removal
// boots it out and takes the plist away.
//
// What it costs when this fails: the watch is never loaded, a refused one
// stays down after make install, or down leaves it to come back at login.
func TestTheWatchIsInstalledRestartedAndRemoved(t *testing.T) {
	drives(t, spec.ManagerLaunchd)
	ctx := context.Background()
	fake := standin.Place(t, t.TempDir(), "launchctl") // built before HOME moves, which the go that builds it reads
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("SKEIN_LAUNCHCTL", fake)
	t.Setenv("SKEIN_FAKE_LAUNCHCTL_DIR", dir)
	h := New()
	u := spec.ServiceUnit{Label: h.Label("acme"), Skein: "/usr/local/bin/skein", Dir: "/w", Args: []string{},
		Log: filepath.Join(t.TempDir(), "skein", "acme", "watch.log")}
	before := logFolderAtLoad(t, &h, u.Log, "bootstrap")
	if err := h.Install(ctx, u); err != nil {
		t.Fatal(err)
	}
	if !*before {
		t.Error("launchd was asked to load the watch before its log's folder was made at 0700")
	}
	path, _ := h.UnitFile(u.Label)
	if b, err := os.ReadFile(path); err != nil || string(b) != string(h.Unit(u)) {
		t.Fatalf("the plist at %s: %v", path, err)
	}
	if j, err := h.State(ctx, u.Label); err != nil || j.Phase != spec.PhaseRunning || j.Path != path {
		t.Errorf("installed: %+v %v", j, err)
	}
	t.Setenv("SKEIN_FAKE_LAUNCHCTL_CODESIGN", "1")
	if err := h.Restart(ctx, u.Label); err != nil {
		t.Fatal(err)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls.log"))
	again := "kickstart gui/" + strconv.Itoa(os.Getuid()) + "/dev.skein.acme\n" //nolint:forbidigo // the gui domain go-proc/service names, by this user's id
	if !strings.Contains(string(calls), "kickstart -k gui/") || !strings.Contains(string(calls), again) {
		t.Errorf("the restart after a refused spawn:\n%s", calls)
	}
	if j, _ := h.State(ctx, u.Label); j.Phase != spec.PhaseRunning {
		t.Errorf("after the second kickstart: %+v", j)
	}
	if err := h.Remove(ctx, u.Label); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the plist is still there: %v", err)
	}
	if j, err := h.State(ctx, u.Label); err != nil || j.Installed {
		t.Errorf("removed: %+v %v", j, err)
	}
}

// logFolderAtLoad wraps h's runner: the bool it returns says whether log's
// folder was there, at 0700, when the service tool was first asked to load
// the unit, a call that names verb.
func logFolderAtLoad(t *testing.T, h *Host, log, verb string) *bool {
	t.Helper()
	if _, err := os.Stat(filepath.Dir(log)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the log's folder is there before the install: %v", err)
	}
	ok, asked, run := false, false, h.Run
	h.Run = func(ctx context.Context, argv []string) ([]byte, int, error) {
		if !asked && slices.Contains(argv, verb) {
			asked = true
			fi, err := os.Stat(filepath.Dir(log))
			ok = err == nil && fi.IsDir() && fi.Mode().Perm() == 0o700
		}
		return run(ctx, argv)
	}
	return &ok
}

// Under go test the runner never reaches the machine's launchctl: with no
// SKEIN_LAUNCHCTL it is refused, a relative one is refused, and nothing
// but the service tool is run at all; the fake it names does run, so the
// refusals are not a runner that refuses everything (as tmux's).
//
// What it costs when this fails: a test run loads or boots out a real
// launchd agent on the developer's machine, which may be a fleet's watch.
func TestTheRunnerNeverRunsTheMachinesToolInATest(t *testing.T) {
	ctx := context.Background()
	t.Setenv("SKEIN_LAUNCHCTL", "")
	if _, _, err := Exec(ctx, []string{"launchctl", "print"}); !errors.Is(err, ErrToolInTest) {
		t.Errorf("no SKEIN_LAUNCHCTL: %v", err)
	}
	t.Setenv("SKEIN_LAUNCHCTL", "fake/launchctl")
	if _, _, err := Exec(ctx, []string{"launchctl", "print", "gui/501/com.example.skein.acme"}); err == nil || !strings.Contains(err.Error(), "not an absolute path") {
		t.Errorf("relative: %v", err)
	}
	for _, argv := range [][]string{nil, {}, {"sh", "-c", "true"}, {"tmux", "list-sessions"}, {"/bin/launchctl", "print"}} {
		if _, _, err := Exec(ctx, argv); !errors.Is(err, ErrNotATool) {
			t.Errorf("%q: %v", argv, err)
		}
	}
	fake := standin.Place(t, t.TempDir(), "launchctl")
	dir := t.TempDir()
	t.Setenv("SKEIN_LAUNCHCTL", fake)
	t.Setenv("SKEIN_FAKE_LAUNCHCTL_DIR", dir)
	_, code, err := Exec(ctx, []string{"launchctl", "print", "gui/501/com.example.skein.acme"})
	calls, _ := os.ReadFile(filepath.Join(dir, "calls.log"))
	if err != nil || code != 113 || string(calls) != "print gui/501/com.example.skein.acme\n" {
		t.Errorf("the fake did not run (%d, %v): %q", code, err, calls)
	}
}

// A log an older unit left readable by others is made the owner's alone
// before the install, which go-proc/service otherwise refuses; one already
// the owner's is as it was, and a missing one is go-proc/service's to make.
//
// What it costs when this fails: the first engine enable after an
// upgrade refuses the Engine's unit over a log the system wrote at 0644.
func TestAnOlderUnitsLogIsMadeTheOwnersAlone(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	if err := ownersLog(filepath.Join(dir, "missing.log")); err != nil {
		t.Errorf("a missing log: %v", err)
	}
	for _, c := range []struct {
		mode, want os.FileMode
	}{{0o644, 0o600}, {0o600, 0o600}, {0o640, 0o600}, {0o400, 0o600}} {
		log := filepath.Join(dir, strconv.FormatUint(uint64(c.mode), 8)+".log")
		if err := os.WriteFile(log, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(log, c.mode); err != nil {
			t.Fatal(err)
		}
		if err := ownersLog(log); err != nil {
			t.Errorf("%o: %v", c.mode, err)
		}
		// What this system makes of the wanted mode: not each keeps all of it.
		like := log + ".want"
		f, err := os.Create(like)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(like, c.want); err != nil {
			t.Fatal(err)
		}
		want, err := os.Stat(like)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.Stat(log)
		if err != nil {
			t.Fatal(err)
		}
		if g, w := got.Mode(), want.Mode(); g != w {
			t.Errorf("%o: the log is %v, want %v", c.mode, g, w)
		}
	}
}

// A start through the unit is waited for longer than the unit's own pause
// and the Engine's start together, whatever pause the machine sets, and
// whether the unit the system holds is from before it was set.
//
// What it costs when this fails: a restart says the Engine is down while
// the system is only sitting out the pause.
func TestAStartIsWaitedForPastTheUnitsPause(t *testing.T) {
	t.Parallel()
	older := description(spec.ServiceUnit{}).RestartDelay
	for _, r := range []spec.ServiceRestart{{}, {Pause: 5 * time.Second}, {Pause: 5 * time.Minute}, {Off: true}} {
		pause := max(older, description(spec.ServiceUnit{Restart: r}).RestartDelay)
		if wait := r.StartWait(); older == 0 || wait < pause+spec.EngineStartWait {
			t.Errorf("%+v: a start is waited for %s, and the unit's pause %s and a start of %s take longer", r, wait, pause, spec.EngineStartWait)
		}
	}
}
