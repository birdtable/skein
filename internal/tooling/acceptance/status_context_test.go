package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// status names the context each agent compacts at from its kind's file,
// as the start passes it as --autocompact: an agent's one line in the
// roster sets no context.
//
// What it costs when this fails: every agent of a one-line roster read
// "context unread" with no limit, in the second live trial.
func TestStatusNamesTheKindsContext(t *testing.T) {
	t.Parallel()
	root, _, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	_ = os.MkdirAll(filepath.Join(root, "kinds"), 0o700)
	p := filepath.Join(root, "kinds", "builder.toml")
	b, _ := os.ReadFile(p)
	if err := os.WriteFile(p, append(b, []byte("\ncontext = 120_000\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("fleet", "check"); r.Code != 0 {
		t.Fatalf("check: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "show"); !strings.Contains(r.Out(), "context unread of 120") {
		t.Errorf("status: exit %d:\n%s", r.Code, r.Out())
	}
}
