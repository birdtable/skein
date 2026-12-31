package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// On Linux engine enable writes the Engine's systemd user unit, and says the
// linger step for a person; doctor reads the loaded unit as running the
// fleet's rounds. With no systemd user session it says so in one line with
// the step, ends failed, and writes nothing.
//
// What it costs when this fails: a Linux Engine that dies stays dead and a
// reboot brings none back, or enable fails half-way where systemd can't run.
func TestTheEnginesSystemdUnitOnLinux(t *testing.T) {
	if m := Service.Manager(); m != spec.ManagerSystemd {
		t.Skipf("go-proc/service drives %q here, and systemctl is systemd's", m) //nolint:forbidigo // tests.admission.5: go-proc/service drives the manager it runs under alone
	}
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	isolate.Home(t, t.TempDir())
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	t.Setenv("USER", "you")
	bin := filepath.Join(t.TempDir(), "skein")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	runsAs(t, bin)
	t.Setenv("PATH", "/usr/bin:/bin")
	unit := filepath.Join(cfg, "systemd", "user", "skein-engine.service")
	enable := func() (string, int) {
		t.Helper()
		out, code := capture(t, func() int { return EngineEnable(t.Context(), envDirs(t)) })
		return strings.Join(strings.Fields(out), " "), code
	}

	dryRun(t, true)
	if out, _ := enable(); strings.Contains(out, "launchd") || exists(unit) {
		t.Fatalf("a dry engine enable on Linux names launchd, or wrote the unit:\n%s", out)
	}
	con.SetDryRun(false)

	t.Setenv("SKEIN_FAKE_SYSTEMCTL_FAULT", "1")
	if out, code := enable(); code != ending.Code(ending.Failed) || !strings.Contains(out, "this shell can't reach") && !strings.Contains(out, "with no systemd user session") || exists(unit) {
		t.Fatalf("no user session: exit %d\n%s", code, out)
	}
	t.Setenv("SKEIN_FAKE_SYSTEMCTL_FAULT", "")

	if out, code := enable(); code != 0 || !strings.Contains(out, "loginctl enable-linger you") || !strings.Contains(out, "start at login is on") {
		t.Errorf("engine enable: exit %d\n%s", code, out)
	}
	if b, err := os.ReadFile(unit); err != nil || !strings.Contains(string(b), "ExecStart="+engine.Beside(bin)+"\n") ||
		!strings.Contains(string(b), watchUnitVar+"=skein-engine.service") {
		t.Fatalf("the unit: %v\n%s", err, b)
	}
	loadedEngine(t)
	ownsAcme(t, p.file)
	if w := strings.Join(watchWarnings(t.Context(), envDirs(t), p.file), "\n"); !strings.Contains(w, "skein-engine.service is running acme's rounds") {
		t.Errorf("doctor: %s", w)
	}
}

// Where the login service could not be asked, the step is to sign in to the
// account itself, whichever manager it is; where none runs, it is the manager's
// own step, and nothing where a login always has one; no other failure has one.
//
// What it costs when this fails: a person in a container, or after su, is sent
// to mend what is not broken, or told nothing.
func TestTheStepWithNoLoginServiceIsTheManagersOwn(t *testing.T) { //nolint:paralleltest // serial: it swaps serviceWays
	none, unread := fmt.Errorf("%w: no bus", spec.ErrNoLoginService), fmt.Errorf("%w: its socket is there", spec.ErrLoginServiceUnread)
	for _, own := range []string{"", "; log in, or run "} {
		swap(t, &serviceWays, spec.ServiceWays{NoSession: own})
		if got := noSession(unread); !strings.Contains(got, "sign in to the account itself") {
			t.Errorf("ways %q, one that could not be asked: %q", own, got)
		}
		want := ""
		if own != "" {
			want = own + engineLine()
		}
		if got := noSession(none); got != want {
			t.Errorf("ways %q, none runs: %q, want %q", own, got, want)
		}
		if got := noSession(os.ErrPermission); got != "" {
			t.Errorf("ways %q, another failure: %q", own, got)
		}
	}
}
