package acceptance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-gitrun/gitenv/gittest"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// No damage, part one, through the binary against the fake
// tmux and the fake claude: the two edges a person meets first. A start
// past the cap is refused and says why, with "cap" as start --json's guard
// and "cap N reached" leading the reason, the code the run log reads, and
// the plain start --apply logs it queued in the ledger with the reason it
// printed, as up's round does, while its dry run logs nothing (R1). A stop
// of an agent whose tree holds a commit no remote has is refused, the
// session left running, and says what is unsaved, the count and the
// branch, in its output and in the ledger's refused stop line alike.
//
// What it costs when this fails: a start goes past the cap, or a stop ends
// a session holding work no remote has, or either refusal happens and
// nobody can read back why.
func TestTrustNoDamageStartStop(t *testing.T) {
	t.Parallel()
	env, run, agents := startMachine(t)
	if r := run("agent", "start", "builder-1", "--apply"); r.Code != 0 {
		t.Fatalf("start builder-1: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "add", "hub", "--kind", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("add hub: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(agents, "hub"))
	if err := os.MkdirAll(filepath.Join(env["XDG_CONFIG_HOME"], "skein"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml"), enginetest.Machine("cap = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const (
		capReason = "cap 1 reached (1 running)"
		capSaid   = "tidy's share of this computer is 1 agent, and 1 is running"
	)

	// the start: held by the cap, which its dry run names as its guard
	if r := run("agent", "start", "hub", "--json", "--dry-run"); r.Code != 0 || !strings.Contains(r.Stdout, `"guard": "cap"`) {
		t.Errorf("start hub --json: exit %d, want 0 with the cap as its guard:\n%s", r.Code, r.Out())
	}
	// The fleet's loop runs from the first start on and queues hub too: the
	// lines it writes are skein's own, and none of them is the dry run's.
	if l, ok := lineBy(t, env, "operator", "hub", "queued"); ok {
		t.Errorf("start hub's dry run logged %+v: a dry run writes nothing (R1)", l)
	}
	r := run("agent", "start", "hub", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "hub   queued: "+capSaid) {
		t.Errorf("start hub --apply: exit %d, want 0 with %q:\n%s", r.Code, capSaid, r.Out())
	}
	if l, ok := lineBy(t, env, "operator", "hub", "queued"); !ok || l.Reason != capReason {
		t.Errorf("the ledger's queued line for the plain start of hub: %+v (found %v), want the cap as its reason, %q", l, ok, capReason)
	}
	r = run("fleet", "start", "--apply")
	if !strings.Contains(r.Out(), "0 started, 1 queued") {
		t.Errorf("up --apply: exit %d, want hub counted as queued:\n%s", r.Code, r.Out())
	}
	if n := strings.Count(calls(t, env), "new-session"); n != 1 {
		t.Fatalf("%d sessions started, want builder-1's alone: the cap let hub through:\n%s", n, calls(t, env))
	}
	if l, ok := ledgerLine(t, env, "hub", "queued"); !ok || !strings.HasPrefix(l.Reason, "cap 1 reached") {
		t.Errorf("the ledger's queued line for hub: %+v (found %v), want a reason led by \"cap 1 reached\"", l, ok)
	}

	// the stop: refused over a commit no remote has, naming what is unsaved
	builder := filepath.Join(agents, "builder-1")
	gittest.Write(t, builder, map[string]string{"work.txt": "a day's work\n"})
	gittest.Commit(t, builder, "work no remote has")
	const unsaved = "1 commit isn't pushed"
	done := clitest.ClaudeHooks(t, env, "tidy")
	r = run("agent", "stop", "builder-1", "--apply", "--wait", "20s")
	done()
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "builder-1   not stopped: "+unsaved+". Nothing was touched.\n") {
		t.Errorf("stop builder-1 --apply: exit %d, want refused naming %q:\n%s", r.Code, unsaved, r.Out())
	}
	if strings.Contains(calls(t, env), "kill-session") {
		t.Errorf("a refused stop closed the session:\n%s", calls(t, env))
	}
	if l, ok := ledgerLine(t, env, "builder-1", "refused stop"); !ok || l.Reason != "refused stop: "+unsaved {
		t.Errorf("the ledger's refused stop for builder-1: %+v (found %v), want the reason %q", l, ok, "refused stop: "+unsaved)
	}
}

// ledgerLine is the last line of the ledger for agent with action.
func ledgerLine(t *testing.T, env map[string]string, agent, action string) (loggedLine, bool) {
	t.Helper()
	return lineBy(t, env, "", agent, action)
}

// A loggedLine is what these tests read of a ledger line.
type loggedLine struct{ Agent, Action, Reason, By string }

// lineBy is ledgerLine of the lines by wrote alone, and of every line where
// by is empty.
func lineBy(t *testing.T, env map[string]string, by, agent, action string) (loggedLine, bool) {
	t.Helper()
	var found loggedLine
	ok := false
	for _, s := range ledgerLines(t, env) {
		var l loggedLine
		if json.Unmarshal([]byte(s), &l) == nil && l.Agent == agent && l.Action == action && (by == "" || l.By == by) {
			found, ok = l, true
		}
	}
	return found, ok
}
