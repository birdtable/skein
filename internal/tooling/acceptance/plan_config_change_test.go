package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// A roster edit that changes model for one of two running agents: plan
// prints that agent's key, its old and new value and that it applies at
// the agent's next start, prints nothing for the agent whose config did not
// change, and ends failed as for any difference; the dry run writes
// nothing, so the config each start recorded stays the one it ran with
// (#1766, G-536, R1).
//
// What it costs when this fails: a roster edit under a running fleet shows
// nothing in plan, and the steward reads each change back with config show
// --json.
func TestPlanConfigChange(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	b, err := os.ReadFile(filepath.Join("testdata", "config-change", "skein.toml"))
	if err != nil {
		t.Fatal(err)
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "skein.toml"), string(b))
	for _, a := range []string{"builder-2", "builder-3"} {
		pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", a))
	}
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	for _, a := range []string{"builder-2", "builder-3"} {
		if r := run("start", a, "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
			t.Fatalf("start %s --apply: exit %d:\n%s", a, r.Code, r.Out())
		}
	}
	const changed = "builder-2: model vendor-a -> vendor-b, applies at its next start"
	if r := run("plan"); r.Code != 0 || strings.Contains(r.Out(), "model vendor-a") {
		t.Fatalf("plan before the edit: exit %d, want 0 and no changed key:\n%s", r.Code, r.Out())
	}

	startedFile := filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "agents", "builder-2", "config", "started")
	before, err := os.ReadFile(startedFile)
	if err != nil {
		t.Fatalf("the start recorded no config: %v", err)
	}
	write(filepath.Join(dir, "agents", "builder-2.toml"), "model = \"vendor-b\"\n")
	r := run("plan")
	if r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), changed) {
		t.Errorf("plan after the edit: exit %d, want %d and %q:\n%s", r.Code, ending.Code(ending.Failed), changed, r.Out())
	}
	if strings.Contains(r.Out(), "builder-3: model") {
		t.Errorf("plan names builder-3, whose config did not change:\n%s", r.Out())
	}
	if after, err := os.ReadFile(startedFile); err != nil || string(after) != string(before) {
		t.Errorf("the dry run wrote the started config: %q, was %q (%v)", after, before, err)
	}
}
