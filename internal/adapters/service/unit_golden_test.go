package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// analyzed is what systemd-analyze --user verify says of the unit file at
// path, a user unit as skein writes it: its exit code and the lines it
// prints about that file. Nothing printed and exit 0 is a unit systemd
// loads as written; systemd only warns of a key it does not know, so a
// line about the file is red whatever the exit code.
func analyzed(t *testing.T, tool, path string) (int, []string) {
	t.Helper()
	r, err := gp.Run(t.Context(), gp.Cmd{
		Path: tool, Args: []string{"--user", "verify", path},
		Env:     testkit.Clean(os.Environ()),
		Timeout: time.Minute, MaxOutput: 256 << 10,
	})
	if err != nil {
		t.Fatalf("systemd-analyze verify %s: %v", path, err)
	}
	var about []string
	for l := range strings.SplitSeq(string(r.Stdout)+string(r.Stderr), "\n") {
		if strings.Contains(l, filepath.Base(path)) {
			about = append(about, l)
		}
	}
	return r.Code, about
}

// #2734: the systemd user unit skein writes is one systemd itself accepts.
// The unit is rendered as testdata/skein-engine.service holds it, but with a
// program, a folder and a log that exist on this machine, and
// systemd-analyze verify loads it: exit 0, and not a line about the file.
// The same unit with a directive systemd does not know is red, so the
// check is seen to catch one here. Where systemd-analyze is not installed
// (the Mac, the Linux container) the test skips and says so; the Linux
// box runs it.
//
// What it costs when this fails: a change to the unit's text that systemd
// ignores or refuses goes out, and on Linux the Engine never starts at login.
func TestTheSystemdUnitIsOneSystemdAnalyzeAccepts(t *testing.T) {
	t.Parallel()
	drives(t, spec.ManagerSystemd)
	tool, err := exec.LookPath("systemd-analyze")
	if err != nil {
		t.Skip("systemd-analyze is not installed here; the Linux box runs this") //nolint:forbidigo // tests.admission.5: the check needs systemd's own tool, which a Mac and the Linux container lack
	}
	dir := t.TempDir()
	skein := filepath.Join(dir, "my tools", "skein")
	if err := os.MkdirAll(filepath.Dir(skein), 0o700); err != nil {
		t.Fatal(err)
	}
	isolate.WriteProgram(t, skein, []byte("#!/bin/sh\nexit 0\n"), 0o700)
	u := unitFor()
	u.Skein, u.Dir, u.Log = skein, dir, filepath.Join(dir, "engine.log")
	body := Host{Kind: spec.ManagerSystemd}.Unit(u)

	write := func(name string, b []byte) string {
		t.Helper()
		sub := filepath.Join(dir, name)
		if err := os.MkdirAll(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(sub, u.Label)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if code, about := analyzed(t, tool, write("unit", body)); code != 0 || len(about) > 0 {
		t.Errorf("systemd-analyze verify of skein's unit: exit %d:\n%s\nthe unit:\n%s", code, strings.Join(about, "\n"), body)
	}
	bad := strings.Replace(string(body), "Restart=on-failure\n", "Restart=on-failure\nRestartForever=yes\n", 1)
	if code, about := analyzed(t, tool, write("unknown", []byte(bad))); code == 0 && len(about) == 0 {
		t.Errorf("systemd-analyze verify passed a unit with a directive systemd does not know, so this test cannot see one:\n%s", bad)
	}
}
