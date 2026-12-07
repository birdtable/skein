package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// bootoutRefused is launchd answering that the watch is installed, then
// refusing to drop it; its other calls are the fake's.
type bootoutRefused struct{ spec.Service }

func (bootoutRefused) State(context.Context, string) (spec.ServiceJob, error) {
	return spec.ServiceJob{Installed: true, Phase: spec.PhaseRunning}, nil
}

func (bootoutRefused) Remove(context.Context, string) error { return errors.New("error 141") }

// Where launchd refuses the bootout of a fleet's own unit from before the
// Engine, the job is still loaded, so down refuses, naming the refusal, and
// keeps the plist, never saying the watch is down.
//
// What it costs when this fails: down says the watch is down while launchd
// still holds it, KeepAlive starts it again, and no plist is left to unload.
func TestDownRefusesWhenLaunchdRefusesTheBootout(t *testing.T) { //nolint:paralleltest // serial: swaps launchd and launchdHere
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
