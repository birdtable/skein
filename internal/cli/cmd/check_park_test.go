package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// check warns of idle_timeout = never with no park_after, which make-room
// does not read, and not once park_after is set.
//
// What it costs when this fails: an agent a roster says never stops is
// parked at its prompt while its work runs elsewhere.
func TestCheckWarnsNeverIdleTimeoutIsStillParked(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	const roster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 3
[[agent]]
name = "hub"
role = "orchestrator"
repo = "acme/a"
worktree = "hub"
[[agent]]
name = "e2e"
role = "builder"
reports_to = "hub"
repo = "acme/a"
worktree = "e2e"
[defaults]
idle_timeout = "never"
`
	run := func(text string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "skein.toml")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		out, code := capture(t, func() int { return Check(path) })
		if code != 0 {
			t.Fatalf("exit %d: a warning is never a refusal\n%s", code, out)
		}
		return out
	}
	says(t, "check", run(roster), "idle_timeout = never does not stop pausing: a start short of room can pause e2e once idle 30s", `Set park_after = "never"`)
	if out := run(roster + "park_after = \"never\"\n"); strings.Contains(out, "does not stop pausing") {
		t.Errorf("park_after is set, yet check warns:\n%s", out)
	}
}
