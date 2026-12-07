package acceptance

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/standdown"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// A stand-down asked of a session, which then crashed, is not asked
// of the run that resumes it. The resume keeps the session id the request
// names, so before the fix its first Stop was blocked with "stand down
// now", an hour after the stop that asked it.
//
// What it costs when this fails: an agent restarted to work is told to
// stand down by a request nobody stands behind, and stops mid-ticket.
func TestAStandDownDoesNotOutliveTheRunItAsked(t *testing.T) {
	t.Parallel()
	_, env, run := fleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("up", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("up: exit %d:\n%s", r.Code, r.Out())
	}
	hadATurn(t, env, "tidy", "builder", filepath.Join(agents, "builder"))
	b, _ := os.ReadFile(filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "agents", "builder", "launch.json"))
	var l struct{ Session string }
	if json.Unmarshal(b, &l) != nil || l.Session == "" {
		t.Fatalf("launch.json: %s", b)
	}

	// a stop asked it, and the run ended before it stood down
	if _, err := standdown.Ask(paths.Dirs{State: stateOf(env)}, "tidy", "builder", l.Session, "stop", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env["SKEIN_FAKE_TMUX_DIR"], "sessions", "tidy_builder", "dead"), []byte("137\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Claude's record of a process that ended is gone with it.
	if err := os.WriteFile(filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-agents.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A start that cannot read the machine's claude command lines launches nothing and says so
	// (R4: ps is bounded, and a loaded runner can run past it): that refusal is asked again, up to
	// a minute, and any other answer is the test's.
	var r clitest.Result
	for deadline := time.Now().Add(time.Minute); ; {
		r = run("up", "--apply")
		if r.Code == 0 || !strings.Contains(r.Out(), "the machine's claude command lines") || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Second) //nolint:forbidigo // sleep-polls: a refused start asked again, which signals nothing
	}
	if r.Code != 0 || !strings.Contains(calls(t, env), "--resume "+l.Session) {
		t.Fatalf("up did not resume the crashed run: exit %d:\n%s\n%s", r.Code, r.Out(), calls(t, env))
	}

	hook := map[string]string{"SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "builder"}
	for k, v := range env {
		hook[k] = v
	}
	r = clitest.RunStdin(t, t.TempDir(), hook, `{"session_id": "`+l.Session+`", "hook_event_name": "Stop", "stop_hook_active": false}`, "hook", "claude", "Stop")
	if r.Code != 0 || strings.Contains(r.Out(), "stand down") {
		t.Errorf("the resumed run was told to stand down: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := standdown.Read(paths.Dirs{State: stateOf(env)}, "tidy", "builder"); !errors.Is(err, standdown.ErrNone) {
		t.Errorf("the request outlived the run it asked: %v", err)
	}
}
