package service

import (
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The plist runs the Engine, skein-engine with no argument, at login and
// again when it dies, logs under the state folder and carries setup's
// environment; it is well formed with
// a name XML reads specially, and is held to its golden (SKEIN_GOLDEN=write
// writes it again).
func TestThePlistRunsTheWatchAndKeepsItAlive(t *testing.T) {
	t.Parallel()
	if got := (Host{Kind: spec.ManagerLaunchd}).EngineLabel(); got != "dev.skein.engine" {
		t.Errorf("the Engine's label: %s", got)
	}
	drives(t, spec.ManagerLaunchd)
	b := Host{}.Unit(spec.ServiceUnit{Label: "dev.skein.engine", Skein: "/usr/local/bin/skein-engine", Dir: "/s/a&b/engine",
		Log: "/s/a&b/engine/engine.log", Args: []string{},
		Env: map[string]string{"PATH": "/usr/local/bin:/usr/bin", "XDG_STATE_HOME": "/s/a&b"}})
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(filepath.Join("testdata", "launchd.plist"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(string(b), "<key>ProcessType</key><string>Interactive</string>") {
		t.Errorf("the plist sets no ProcessType, so launchd throttles the Engine below the builds:\n%s", b)
	}
	d := xml.NewDecoder(strings.NewReader(string(b)))
	d.Strict = true
	for {
		if _, err := d.Token(); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			t.Fatalf("%v\n%s", err, b)
		}
	}
	want, err := os.ReadFile(filepath.Join("testdata", "launchd.plist"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != string(want) {
		t.Errorf("the plist:\n%s\nwant testdata/launchd.plist:\n%s", b, want)
	}
}

// The PATH reaches skein, tmux and the runtime where setup found
// them, keeps setup's own folders after, and ends on launchd's default.
func TestTheLaunchdPathReachesTheTools(t *testing.T) {
	t.Parallel()
	tm, cl, bare := t.TempDir(), t.TempDir(), t.TempDir()
	for _, f := range []string{filepath.Join(tm, proc.LocalFileName("tmux")), filepath.Join(cl, proc.LocalFileName("claude"))} {
		if err := os.WriteFile(f, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(bare, "claude"), nil, 0o600)
	path := strings.Join([]string{bare, "relative", cl, tm}, string(filepath.ListSeparator))
	bin := isolate.TempDir(t)
	got := filepath.SplitList(Host{}.UnitPath(filepath.Join(bin, "skein"), path, "claude"))
	want := []string{bin, tm, cl, bare, "/usr/bin", "/bin", "/usr/sbin", "/sbin"}
	if !slices.Equal(got, want) {
		t.Errorf("%v\nwant %v", got, want)
	}
}
