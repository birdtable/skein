package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// On Linux up --apply --watch writes its project's systemd
// user unit, has systemctl --user enable and start it, says the linger step
// for a person, and returns; doctor reads it as running; down disables it
// and deletes the unit. With no systemd user session, up says so in one
// line with the step and ends failed, and writes nothing.
//
// What it costs when this fails: a Linux watch that dies stays dead and a
// reboot brings none back, or up fails half-way where systemd can't run.
func TestUpWatchInstallsItsSystemdUnitOnLinux(t *testing.T) {
	if goruntime.GOOS != "linux" { //nolint:forbidigo // go-proc/service drives the system it runs on, and systemctl is Linux's
		t.Skip("go-proc/service drives systemctl on Linux only") //nolint:forbidigo // as above
	}
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	t.Setenv("HOME", t.TempDir())
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("USER", "you")
	bin := filepath.Join(t.TempDir(), "skein")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	swap(t, &skeinPath, func() string { return bin })
	t.Setenv("PATH", "/usr/bin:/bin")
	unit := filepath.Join(cfg, "systemd", "user", "skein-watch-acme.service")

	dryRun(t, true)
	out, _ := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) })
	if !strings.Contains(out, "--apply writes its systemd user unit") || strings.Contains(out, "launchd") || exists(unit) {
		t.Fatalf("a dry up --watch on Linux names launchd, or wrote the unit:\n%s", out)
	}
	con.SetDryRun(false)

	t.Setenv("SKEIN_FAKE_SYSTEMCTL_FAULT", "1")
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) })
	if code != ending.Code(ending.Failed) || !strings.Contains(strings.Join(strings.Fields(out), " "), "with no systemd user session") || exists(unit) {
		t.Fatalf("no user session: exit %d\n%s", code, out)
	}
	t.Setenv("SKEIN_FAKE_SYSTEMCTL_FAULT", "")

	out, code = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) })
	flat := strings.Join(strings.Fields(out), " ")
	for _, want := range []string{"load skein-watch-acme.service", "runs under systemd", "loginctl enable-linger you"} {
		if code != 0 || !strings.Contains(flat, want) {
			t.Errorf("up --apply --watch lacks %q: exit %d\n%s", want, code, out)
		}
	}
	if b, err := os.ReadFile(unit); err != nil || !strings.Contains(string(b), "--watch --foreground --file") ||
		!strings.Contains(string(b), watchUnitVar+"=skein-watch-acme.service") {
		t.Fatalf("the unit: %v\n%s", err, b)
	}
	if w := strings.Join(watchWarnings(context.Background(), envDirs(t), p.file), "\n"); !strings.Contains(w, "skein-watch-acme.service is running") {
		t.Errorf("doctor: %s", w)
	}
	out, code = capture(t, func() int { return Down(envDirs(t), DownOptions{File: p.file}) })
	if code != 0 || exists(unit) {
		t.Fatalf("down: exit %d\n%s", code, out)
	}
	if j, _ := launchd().State(context.Background(), "skein-watch-acme.service"); j.Installed {
		t.Errorf("down left the unit installed: %+v", j)
	}
}
