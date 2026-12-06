package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The fleet finds a launcher through what the build wired
// (spec.Wired), claude --bg among them, and a launcher nothing wired is
// refused with spec.ErrNotRegistered's words and its name. skein job's
// host is found the same way, and refused in the same words when none is
// wired. cmd/skein's wiring cannot be undone from here, so the test wires
// a fake claude launcher itself and then drops it.
//
// What it costs when this fails: a roster naming a launcher this build
// lacks starts nothing and says so in words no other refusal uses, or the
// claude launcher is found only by the fleet commands' own registry.
func TestAnUnwiredLauncherIsRefusedByName(t *testing.T) {
	wired := new(spec.Launchers)
	swap(t, &spec.Wired, wired)
	held := fake.New()
	if err := wired.Add("claude", func(spec.LauncherOptions) spec.Launcher { return held }, nil); err != nil {
		t.Fatal(err)
	}
	if l, err := launcherFor("claude", spec.LauncherOptions{}); err != nil || l != spec.Launcher(held) {
		t.Fatalf("the wired claude launcher: %v, %v", l, err)
	}

	spec.Wired = new(spec.Launchers) // the registration dropped
	_, err := launcherFor("claude", spec.LauncherOptions{})
	if !errors.Is(err, spec.ErrNotRegistered) || err.Error() != `the launcher "claude": not registered` {
		t.Errorf("an unwired launcher: %v, want %q", err, `the launcher "claude": not registered`)
	}

	newProject(t, fmt.Sprintf(twoAgents, 1))
	mt := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "skein", "machine.toml")
	if err := os.MkdirAll(filepath.Dir(mt), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mt, []byte("[jobs.heavy-test]\nslots = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "ran")
	out, code := capture(t, func() int {
		return Job(envDirs(t), JobOptions{Name: "heavy-test", Argv: []string{"touch", marker}})
	})
	if _, statErr := os.Stat(marker); code != 1 || !strings.Contains(out, "the job host: not registered") || statErr == nil {
		t.Errorf("skein job with no host wired: exit %d, ran %v\n%s", code, statErr == nil, out)
	}
}
