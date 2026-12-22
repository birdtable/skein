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

// On Linux up --apply --watch hands the fleet to the Engine, writes the
// Engine's systemd user unit, has systemctl --user enable and start it,
// says the linger step for a person, and returns; doctor reads the Engine
// as running the fleet's watch; down takes the fleet off the Engine and,
// with none left, leaves the Engine running and its unit, which every
// fleet shares. With no systemd user
// session, up says so in one line with the step and ends failed, and
// writes nothing: neither the unit nor the Engine's list.
//
// What it costs when this fails: a Linux watch that dies stays dead and a
// reboot brings none back, or up fails half-way where systemd can't run.
func TestUpWatchInstallsItsSystemdUnitOnLinux(t *testing.T) {
	if m := Service.Manager(); m != spec.ManagerSystemd {
		t.Skipf("go-proc/service drives %q here, and systemctl is systemd's", m) //nolint:forbidigo // tests.admission.5: go-proc/service drives the manager it runs under alone
	}
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	t.Setenv("HOME", t.TempDir())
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
	up := func() (string, int) {
		t.Helper()
		out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) })
		return strings.Join(strings.Fields(out), " "), code
	}

	dryRun(t, true)
	if out, _ := up(); !strings.Contains(out, "--apply hands the fleet to the Engine and writes its systemd user unit") ||
		strings.Contains(out, "launchd") || exists(unit) || len(handed(t)) != 0 {
		t.Fatalf("a dry up --watch on Linux names launchd, or wrote the unit or the list:\n%s", out)
	}
	con.SetDryRun(false)

	t.Setenv("SKEIN_FAKE_SYSTEMCTL_FAULT", "1")
	if out, code := up(); code != ending.Code(ending.Failed) || !strings.Contains(out, "with no systemd user session") || exists(unit) || len(handed(t)) != 0 {
		t.Fatalf("no user session: exit %d, the list %v\n%s", code, handed(t), out)
	}
	t.Setenv("SKEIN_FAKE_SYSTEMCTL_FAULT", "")

	out, code := up()
	for _, want := range []string{"hand acme to the Engine", "load skein-engine.service", "runs in the Engine's worker under systemd", "loginctl enable-linger you"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("up --apply --watch lacks %q: exit %d\n%s", want, code, out)
		}
	}
	if b, err := os.ReadFile(unit); err != nil || !strings.Contains(string(b), "ExecStart="+engine.Beside(bin)+"\n") ||
		!strings.Contains(string(b), watchUnitVar+"=skein-engine.service") {
		t.Fatalf("the unit: %v\n%s", err, b)
	}
	if got := handed(t); len(got) != 1 || got[0].Name != "acme" {
		t.Errorf("the Engine's list: %v", got)
	}
	if w := strings.Join(watchWarnings(t.Context(), envDirs(t), p.file), "\n"); !strings.Contains(w, "skein-engine.service is running acme's watch") {
		t.Errorf("doctor: %s", w)
	}
	out, code = capture(t, func() int { return Down(envDirs(t), DownOptions{File: p.file}) })
	if code != 0 || !exists(unit) || len(handed(t)) != 0 {
		t.Fatalf("down: exit %d, the unit kept %v, the list %v\n%s", code, exists(unit), handed(t), out)
	}
	if j, _ := launchd().State(t.Context(), "skein-engine.service"); !j.Installed {
		t.Errorf("down disabled the Engine, which every fleet shares: %+v", j)
	}
}
