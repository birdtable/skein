package acceptance

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// asked is a listener at the Engine's socket in state that answers nothing
// and counts the connections made to it, closed when t ends. A system with
// no Unix socket ends the test.
func asked(t *testing.T, state string) *atomic.Int32 {
	t.Helper()
	folder := filepath.Join(state, spec.EngineSocketFolder)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", filepath.Join(folder, spec.EngineSocketName))
	if err != nil {
		t.Skipf("no Unix socket here: %v", err) //nolint:forbidigo // tests.admission.5: Windows has no Unix socket, and the Engine none there
	}
	var n atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if err == nil {
				n.Add(1)
				_ = c.Close()
			}
		}
	}()
	t.Cleanup(func() { _ = l.Close() })
	return &n
}

// The hook never asks the Engine, so it never starts it: the hook's events,
// run from a person's own session in a fleet's folder with something at the
// Engine's socket, make no connection to it, where a person's up --apply in
// the same place asks it at once.
//
// What it costs when this fails: a hook, which runs at every turn of every
// session and has a budget of milliseconds, waits on the Engine or starts
// its unit, and every agent's turn is held behind it.
func TestTheHookNeverAsksTheEngine(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the socket's path is held to its length
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	n := asked(t, filepath.Join(env["XDG_STATE_HOME"], "skein"))
	const session = `"session_id":"0f1e2d3c-4b5a-4968-8776-655443322110"`
	for _, h := range []struct{ event, payload string }{
		{"SessionStart", `{` + session + `,"source":"startup","cwd":"` + dir + `"}`},
		{"UserPromptSubmit", `{` + session + `,"prompt":"go on","cwd":"` + dir + `"}`},
		{"Stop", `{` + session + `,"cwd":"` + dir + `"}`},
		{"SessionEnd", `{` + session + `,"reason":"exit","cwd":"` + dir + `"}`},
	} {
		if r := clitest.RunStdin(t, dir, env, h.payload, "hook", "claude", h.event); r.Code != 0 {
			t.Errorf("hook claude %s: exit %d:\n%s", h.event, r.Code, r.Out())
		}
	}
	if got := n.Load(); got != 0 {
		t.Errorf("the hook asked the Engine %d times, want never", got)
	}
	if r := run("up", "--apply"); r.Code != 0 || n.Load() == 0 {
		t.Errorf("a person's up --apply: exit %d, the Engine asked %d times, want at least once:\n%s", r.Code, n.Load(), r.Out())
	} else if !strings.Contains(r.Out(), "Engine") {
		t.Errorf("up --apply said nothing of the Engine that would not answer:\n%s", r.Out())
	}
}
