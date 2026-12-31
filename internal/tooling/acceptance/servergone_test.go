package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// #199, e2e: skein starts an agent that sits at Claude's trust dialog, so
// Claude's list has no session for it, and then the tmux server goes away.
// status says it stopped, and the plan, from the same reading, starts it
// again: never "runs outside skein's launcher" for good, which leaves it to nobody.
//
// What it costs when this fails: a reboot or a killed server under an agent
// at the dialog leaves it down all night, though the ledger shows skein
// started it.
func TestAnAgentAtTheDialogIsStartedAgainWhenItsServerGoes(t *testing.T) {
	t.Parallel()
	_, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env[clitest.VarData], "skein", "tidy", "agents", "builder-1"))
	if r := run("fleet", "init"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start"); r.Code != 0 || !strings.Contains(r.Out(), "1 started") {
		t.Fatalf("up: exit %d:\n%s", r.Code, r.Out())
	}
	// At the dialog: Claude trusts no folder and lists no session.
	for _, home := range []string{env["CLAUDE_CONFIG_DIR"], env[clitest.VarHome]} {
		if home == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"oauthAccount": {"emailAddress": "ops@example.com"}, "projects": {}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(filepath.Join(home, "fake-agents.json"))
	}
	// the Engine's reading can be from before the files changed, so one look is not enough
	dialog := ""
	showUntil(run, func(out string) bool {
		dialog = out
		return strings.Contains(out, "trust this folder")
	})
	if !strings.Contains(dialog, "trust this folder") {
		t.Fatalf("the builder-1 is not at the dialog:\n%s", dialog)
	}
	// The server goes, and its sessions with it.
	if err := os.RemoveAll(filepath.Join(env["SKEIN_FAKE_TMUX_DIR"], "sessions")); err != nil {
		t.Fatal(err)
	}
	// the Engine owns the fleet, so its round may start the builder again, before a look or between two
	again := func() bool { return strings.Count(calls(t, env), "new-session") > 1 }
	said, seen := false, ""
	showUntil(run, func(out string) bool {
		said, seen = strings.Contains(out, "stopped unexpectedly"), out
		return said || again()
	})
	if !said && !again() {
		t.Errorf("status:\n%s", seen)
	}
	// A start between the plan's list of tmux and its list of Claude's sessions
	// is in the second alone, and reads as outside for that one plan: the next has it.
	plan := run("fleet", "start", "-n").Out()
	deadline := time.After(30 * time.Second)
	for strings.Contains(plan, "outside") && again() {
		select {
		case <-deadline:
			t.Fatalf("started again, and the plan still leaves it to nobody:\n%s", plan)
		case <-time.After(200 * time.Millisecond):
			plan = run("fleet", "start", "-n").Out()
		}
	}
	if strings.Contains(plan, "outside") || !strings.Contains(plan, "stopped unexpectedly") && !again() {
		t.Errorf("the plan does not start it again:\n%s", plan)
	}
}
