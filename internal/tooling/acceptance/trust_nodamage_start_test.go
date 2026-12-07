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

// No damage, part one (d001, #2778), through the binary against the fake
// tmux and the fake claude: the two edges a person meets first. A start
// past the cap is refused and says why, with "cap" as start --json's guard
// and "cap N reached" leading the reason, the code the run log reads, and
// the plain start --apply logs it queued in runs.jsonl with the reason it
// printed, as up's round does, while its dry run logs nothing (R1). A stop
// of an agent whose tree holds a commit no remote has is refused, the
// session left running, and says what is unsaved, the count and the
// branch, in its output and in runs.jsonl's refused stop line alike.
//
// What it costs when this fails: a start goes past the cap, or a stop ends
// a session holding work no remote has, or either refusal happens and
// nobody can read back why.
func TestTrustNoDamageStartStop(t *testing.T) {
	t.Parallel()
	env, run, agents := startMachine(t)
	if r := run("start", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("start builder: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("add", "hub", "--kind", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("add hub: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(agents, "hub"))
	if err := os.MkdirAll(filepath.Join(env["XDG_CONFIG_HOME"], "skein"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml"), enginetest.Machine("cap = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runs := filepath.Join(env["XDG_STATE_HOME"], "skein", "runs.jsonl")
	const capReason = "cap 1 reached (1 running)"

	// the start: refused with the cap as its guard and its reason
	if r := run("start", "hub", "--json"); r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Stdout, `"guard": "cap"`) {
		t.Errorf("start hub --json: exit %d, want refused with the cap as its guard:\n%s", r.Code, r.Out())
	}
	if l, ok := ledgerLine(t, runs, "hub", "queued"); ok {
		t.Errorf("start hub's dry run logged %+v: a dry run writes nothing (R1)", l)
	}
	r := run("start", "hub", "--apply")
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "hub is queued 1st: "+capReason) {
		t.Errorf("start hub --apply: exit %d, want refused with %q:\n%s", r.Code, capReason, r.Out())
	}
	if l, ok := ledgerLine(t, runs, "hub", "queued"); !ok || l.Reason != capReason || !strings.Contains(r.Out(), l.Reason) {
		t.Errorf("runs.jsonl's queued line for the plain start of hub: %+v (found %v), want the reason it printed, %q", l, ok, capReason)
	}
	r = run("up", "--apply")
	if !strings.Contains(r.Out(), capReason) {
		t.Errorf("up --apply: exit %d, want the cap's reason:\n%s", r.Code, r.Out())
	}
	if n := strings.Count(calls(t, env), "new-session"); n != 1 {
		t.Fatalf("%d sessions started, want builder's alone: the cap let hub through:\n%s", n, calls(t, env))
	}
	if l, ok := ledgerLine(t, runs, "hub", "queued"); !ok || !strings.HasPrefix(l.Reason, "cap 1 reached") || !strings.Contains(r.Out(), l.Reason) {
		t.Errorf("runs.jsonl's queued line for hub: %+v (found %v), want a reason led by \"cap 1 reached\" and the one up said", l, ok)
	}

	// the stop: refused over a commit no remote has, naming what is unsaved
	builder := filepath.Join(agents, "builder")
	gittest.Write(t, builder, map[string]string{"work.txt": "a day's work\n"})
	gittest.Commit(t, builder, "work no remote has")
	const unsaved = "1 commit on master not pushed"
	done := clitest.ClaudeHooks(t, env, "tidy")
	r = run("stop", "builder", "--apply", "--wait", "20s")
	done()
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "builder is left running: "+unsaved+" (R3)") {
		t.Errorf("stop builder --apply: exit %d, want refused naming %q:\n%s", r.Code, unsaved, r.Out())
	}
	if strings.Contains(calls(t, env), "kill-session") {
		t.Errorf("a refused stop closed the session:\n%s", calls(t, env))
	}
	if l, ok := ledgerLine(t, runs, "builder", "refused stop"); !ok || l.Reason != "refused stop: "+unsaved {
		t.Errorf("runs.jsonl's refused stop for builder: %+v (found %v), want the reason %q", l, ok, "refused stop: "+unsaved)
	}
}

// ledgerLine is the last line of the ledger at path for agent with action.
func ledgerLine(t *testing.T, path, agent, action string) (struct{ Agent, Action, Reason string }, bool) {
	t.Helper()
	var found struct{ Agent, Action, Reason string }
	ok := false
	for _, s := range ledgerLines(path) {
		var l struct{ Agent, Action, Reason string }
		if json.Unmarshal([]byte(s), &l) == nil && l.Agent == agent && l.Action == action {
			found, ok = l, true
		}
	}
	return found, ok
}
