package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// With claude's session list failing and a session record that cannot be
// read (an oversized file stands for it), no rung of the status ladder has
// spoken for the builder tmux holds: status prints unknown, never idle, and
// up --apply starts nothing beside it, the hub being refused on the
// unreadable list (R5, R4).
//
// What it costs when this fails: a runtime whose only rung is the process
// table shows its running agents idle, and a stop or a park takes one for an
// agent at its prompt, or a start doubles one beside itself.
func TestStatusIsUnknownWhenNoRungCanBeRead(t *testing.T) {
	t.Parallel()
	_, env, run := heldAndDeclared(t)
	home := env["CLAUDE_CONFIG_DIR"]
	env["SKEIN_CLAUDE"] = clitest.Claude(t)
	if err := os.WriteFile(filepath.Join(home, "fake-mode"), []byte("fail"), 0o600); err != nil {
		t.Fatal(err)
	}
	sessions := filepath.Join(home, "sessions")
	if err := os.MkdirAll(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessions, "4242.json"), []byte(strings.Repeat("x", 128<<10)), 0o600); err != nil {
		t.Fatal(err)
	}
	// no command outdates the kept reading: the worker's next round sees it
	showUntil(run, func(out string) bool { return !strings.Contains(out, "idle") })
	r := run("fleet", "show")
	if r.Code != ending.Code(ending.Failed) || strings.Contains(r.Stdout, "idle") || !strings.Contains(r.Stdout, "unknown") {
		t.Errorf("status: exit %d, want unknown and no idle:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "show", "--json"); r.Code != ending.Code(ending.Failed) || strings.Contains(r.Stdout, `"idle"`) || !strings.Contains(r.Stdout, `"noList": "claude's session list is unread`) {
		t.Errorf("status --json: exit %d:\n%s", r.Code, r.Out())
	}
	r = run("fleet", "start", "--apply")
	if r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), "refused      hub                 claude's session list is unread") {
		t.Errorf("up --apply: exit %d, want the hub refused on the list:\n%s", r.Code, r.Out())
	}
	if n := strings.Count(calls(t, env), "new-session"); n != 1 {
		t.Errorf("%d sessions started, and the builder-1's was the only one:\n%s", n, calls(t, env))
	}
}

// showUntil asks fleet show each 200 ms, for up to 30 s, until done takes
// what it printed: what changed outside skein is seen at the worker's next
// round.
func showUntil(run func(args ...string) clitest.Result, done func(stdout string) bool) {
	deadline := time.After(30 * time.Second)
	for !done(run("fleet", "show").Stdout) {
		select {
		case <-deadline:
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
}
