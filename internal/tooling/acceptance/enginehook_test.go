package acceptance

import (
	"errors"
	"maps"
	"net"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// asked is a listener where state's record says the Engine's socket is, as
// the Engine records it, that answers nothing and counts the connections
// made to it, closed, and the record put back, when t ends. A system with no Unix socket ends the
// test.
func asked(t *testing.T, state string) *atomic.Int32 {
	t.Helper()
	addr := filepath.Join(testkit.ShortDir(t), spec.EngineSocketName)
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", addr)
	if err != nil {
		t.Skipf("no Unix socket here: %v", err) //nolint:forbidigo // tests.admission.5: Windows has no Unix socket, and the Engine none there
	}
	enginetest.PutsBackSocket(t, state)
	if err := door.Record(state, addr); err != nil {
		t.Fatal(err)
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

// A session's start never asks the Engine: the hook's SessionStart in an
// agent's session gives the brief and makes no connection to something at
// the Engine's socket, where a person's up --apply in the fleet's folder
// asks it at once and, with no answer it can read, applies nothing (R4). That the hook never starts the Engine's unit is held on
// macOS, where launchd has a stand-in (launchd_test.go).
//
// What it costs when this fails: the brief, under the tightest budget of
// any hook, waits on the Engine, and an agent starts with no brief.
func TestASessionsStartNeverAsksTheEngine(t *testing.T) {
	t.Parallel()
	_, env, run := unkeptFleetMachine(t)
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the socket's path is held to its length
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder-1"))
	enginetest.Start(t, isolate.TempDir(t), env) // setup writes the registry, a row of its database
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	roster := rosterOf(t, env, "tidy") // read before the count starts
	n := asked(t, filepath.Join(env["XDG_STATE_HOME"], "skein"))
	agent := map[string]string{"SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "builder-1", "SKEIN_ROSTER": roster, "CLAUDE_PID": ""} // builder's session, as skein starts it
	maps.Copy(agent, env)
	folder := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder-1")
	r := clitest.RunStdin(t, folder, agent, `{"session_id":"0f1e2d3c-4b5a-4968-8776-655443322110","source":"startup"}`, "hook", "claude", "SessionStart")
	if r.Code != 0 || !strings.Contains(r.Stdout, "you are") {
		t.Errorf("hook claude SessionStart: exit %d, and no brief, so the hook's own work never ran:\n%s", r.Code, r.Out())
	}
	if got := n.Load(); got != 0 {
		t.Errorf("the session's start asked the Engine %d times, want never", got)
	}
	if r := run("fleet", "start", "--apply"); r.Code != ending.Code(ending.NotReady) || n.Load() == 0 {
		t.Errorf("a person's up --apply: exit %d, the Engine asked %d times, want not ready after at least one:\n%s", r.Code, n.Load(), r.Out())
	} else if !strings.Contains(r.Out(), "nothing was done: the Engine's answer could not be read") {
		t.Errorf("up --apply did not refuse on the Engine whose answer it could not read:\n%s", r.Out())
	}
}
