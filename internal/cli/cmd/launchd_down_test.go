package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// #3606, 30 Nov on a Mac: launchd answered every call with error 141, so
// down was refused and the watch ran on through the wrap. Now down ends the
// watch by the pid its lock names and takes its plist away: a dry run says
// so and stops nothing; applied, the lock is let go and the plist gone.
//
// What it costs when this fails: on a broken host the one stop for a watch
// can't run, and the watch keeps starting agents a person is standing down.
func TestDownStopsTheWatchByItsLockWhenLaunchdRefuses(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &launchdHere, true)
	onlyTheFake(t)
	plist, _ := launchd().UnitFile("dev.skein.acme")
	if err := os.MkdirAll(filepath.Dir(plist), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plist, []byte("<plist/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	lockFile, _ := projectFile(envDirs(t), "acme", "watch.lock")
	lock, _, err := plan.LockWatch(t.Context(), lockFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM) //nolint:forbidigo // the test reads the terminate that down sends
	// the watch ends on a terminate, and the test's end releases it too: once,
	// so the two releases never race (#3628, drain 8's -race)
	var once sync.Once
	release := func() { once.Do(func() { _ = lock.Release() }) }
	t.Cleanup(func() { signal.Stop(term); release() })
	go func() { <-term; release() }()
	t.Setenv("SKEIN_FAKE_LAUNCHCTL_FAULT", "141")

	dryRun(t, true)
	out, code := capture(t, func() int { return Down(envDirs(t), DownOptions{File: p.file}) })
	flat := strings.Join(strings.Fields(out), " ")
	if code != 0 || !strings.Contains(flat, "error 141") || !strings.Contains(flat, fmt.Sprintf("would stop pid %d", os.Getpid())) || !exists(plist) {
		t.Fatalf("down, dry: exit %d\n%s", code, out)
	}
	if _, held := watching(envDirs(t), "acme"); !held {
		t.Fatal("a dry run stopped the watch")
	}
	con.SetDryRun(false)
	out, code = capture(t, func() int { return Down(envDirs(t), DownOptions{File: p.file}) })
	if code != 0 || exists(plist) || !strings.Contains(out, "down by its lock") {
		t.Fatalf("down: exit %d\n%s", code, out)
	}
	if _, held := watching(envDirs(t), "acme"); held {
		t.Error("the watch still holds its lock")
	}
	out, code = capture(t, func() int { return Down(envDirs(t), DownOptions{File: p.file}) })
	if code == 0 || !strings.Contains(out, "no watch holds") || !strings.Contains(out, "could not read whether") {
		t.Errorf("down again, launchd unread and no watch: exit %d, not a refusal\n%s", code, out)
	}
}

// bootoutRefused is launchd answering that the watch is installed, then
// refusing to drop it; its other calls are the fake's.
type bootoutRefused struct{ spec.Service }

func (bootoutRefused) State(context.Context, string) (spec.ServiceJob, error) {
	return spec.ServiceJob{Installed: true, Phase: spec.PhaseRunning}, nil
}

func (bootoutRefused) Remove(context.Context, string) error { return errors.New("error 141") }

// #3628's review: where launchd refuses the bootout and no watch holds the
// lock, the job is still loaded, so down refuses as it did before #3606 and
// keeps the plist, never saying the watch is down.
//
// What it costs when this fails: down says the watch is down while launchd
// still holds it, KeepAlive starts it again, and no plist is left to unload.
func TestDownRefusesWhenLaunchdRefusesAndNoWatchHoldsTheLock(t *testing.T) { //nolint:paralleltest // serial: swaps launchd and launchdHere
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &launchdHere, true)
	onlyTheFake(t)
	fake := launchd()
	swap(t, &launchd, func() spec.Service { return bootoutRefused{fake} })
	dryRun(t, false)
	plist, _ := launchd().UnitFile("dev.skein.acme")
	if err := os.MkdirAll(filepath.Dir(plist), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plist, []byte("<plist/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int { return Down(envDirs(t), DownOptions{File: p.file}) })
	if code == 0 || strings.Contains(out, "watch is down") || !strings.Contains(out, "could not boot out") || !exists(plist) {
		t.Errorf("down, bootout refused and no watch: exit %d, plist kept %v\n%s", code, exists(plist), out)
	}
}

// #3606: doctor, and the watch on its round, name the host's own faults:
// a user lookup that fails and a launchd that does not answer, each once,
// with what still works and that a reboot clears it. A healthy host has
// none.
//
// What it costs when this fails: every control fails at once with no common
// cause named, and each seat diagnoses it alone, as on 30 Nov and 2 Dec.
func TestDoctorNamesAHostFault(t *testing.T) {
	newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &launchdHere, true)
	onlyTheFake(t)
	ctx := context.Background()
	if got := hostFaults(ctx); len(got) != 0 {
		t.Fatalf("a healthy host: %q", got)
	}
	swap(t, &UserLookup, func(int) string { return "user: lookup userid 501: error 141" })
	t.Setenv("SKEIN_FAKE_LAUNCHCTL_FAULT", "141")
	got := hostFaults(ctx)
	if len(got) != 2 || !strings.Contains(got[0], "the user lookup fails (user: lookup userid 501: error 141)") ||
		!strings.Contains(got[1], "launchd does not answer") || !strings.Contains(got[1], "error 141") {
		t.Fatalf("a broken host: %q", got)
	}
	for _, l := range got {
		if !strings.HasPrefix(l, "host fault: ") || !strings.Contains(l, "a reboot clears it") {
			t.Errorf("not a host fault line: %q", l)
		}
	}
	r := ReadDoctor(ctx, time.Now, "")
	if !strings.Contains(strings.Join(r.Warnings, "\n"), "host fault: the user lookup fails") {
		t.Errorf("doctor's warnings lack the fault: %q", r.Warnings)
	}
}
