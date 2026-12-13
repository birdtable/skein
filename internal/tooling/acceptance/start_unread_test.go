package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// A start the Engine's worker answers from a young reading of its kept
// fleet, the cap leaving room, refuses once claude's list can no longer be
// read where the worker reads it: the launch reads who runs again, live,
// and starts nothing on a list nobody read (R4).
//
// What it costs when this fails: a worker's reading taken a moment before
// the list went unreadable starts an agent beside one it can't see.
func TestAKeptStartRefusesWhenTheWorkersListGoesUnread(t *testing.T) {
	t.Parallel()
	env, run, agents := startMachine(t)
	if r := run("start", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("start builder: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("add", "hub", "--kind", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("add: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(agents, "hub"))
	if err := os.WriteFile(filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-mode"), []byte("fail"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := run("start", "hub", "--apply")
	if r.Code == 0 || r.Code == ending.Code(ending.Refused) && !strings.Contains(r.Out(), "unread") || strings.Contains(calls(t, env), "new-session -d -s tidy_hub") {
		t.Errorf("start hub with the worker's list unread: exit %d, want it refused for the list, and no session:\n%s\n%s", r.Code, r.Out(), calls(t, env))
	}
}
