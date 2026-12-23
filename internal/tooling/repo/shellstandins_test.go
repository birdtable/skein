package repo

import (
	"os"
	"path/filepath"
	"testing"
)

// Tmux, Superset, launchctl, systemctl, hatch, claude, codex, gh and ssh are stood in for by one Go
// program (internal/tooling/standin), so no script for them is left under a
// testdata/fake.
//
// What it costs when this fails: a second stand-in for one program, which a
// Windows test cannot run and which drifts from the one the tests hold.
func TestNoShellStandInIsLeftForWhatGoStandsInFor(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"tmux", "superset", "orca", "launchctl", "systemctl", "hatch", "claude", "codex", "gh", "ssh"} {
		found, err := filepath.Glob(filepath.Join("..", "..", "adapters", "*", "testdata", "fake", name))
		if err != nil {
			t.Fatal(err)
		}
		deeper, err := filepath.Glob(filepath.Join("..", "..", "adapters", "*", "*", "testdata", "fake", name))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range append(found, deeper...) {
			if _, err := os.Stat(p); err == nil {
				t.Errorf("%s is a shell stand-in for %s: skein's is internal/tooling/standin", p, name)
			}
		}
	}
}
