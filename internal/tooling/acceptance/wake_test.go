package acceptance

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// Wake on message, through the binary against the fake tmux: an
// on-demand builder is left by plan until a note is sent to it; a dry send
// posts and starts nothing; send --apply posts, logs a sent line and
// starts it with the note as its first prompt, taken once it launched; a
// second send to it running nudges its hook, whose silence parks it for the
// next round, which resumes it with the note; and a stop
// holds it down whatever is sent, until start, which carries the note.
//
// What it costs when this fails: a lead's work sent to a sleeping agent is
// never delivered, or a message starts what a person stopped.
func TestANoteSentToASleepingAgentWakesIt(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	onDemand := strings.Replace(string(b), `repo = "me/tidy" }`, `repo = "me/tidy", start = "on-demand" }`, 1)
	if onDemand == string(b) {
		t.Fatalf("the roster init wrote:\n%s", b)
	}
	if err := os.WriteFile(roster, []byte(onDemand), 0o600); err != nil {
		t.Fatal(err)
	}
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "builder-1"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start", "-n"); r.Code != 0 || !strings.Contains(r.Out(), "a note sent to it") {
		t.Fatalf("plan of an on-demand agent: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "send", "--held", "builder-1", "--dry-run"); r.Code != 0 || !strings.Contains(r.Out(), "nothing is held for builder-1") {
		t.Fatalf("release with nothing held: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "send", "builder-1", "ticket 41 is yours", "--dry-run"); r.Code != 0 || !strings.Contains(r.Out(), "would post") || !strings.Contains(r.Out(), "builder-1") {
		t.Fatalf("a dry send: exit %d:\n%s", r.Code, r.Out())
	}
	if enginetest.Inbox(t, env, "tidy", "builder-1") != "" || strings.Contains(calls(t, env), "new-session") {
		t.Fatalf("a dry send changed something:\n%s", calls(t, env))
	}

	if r := run("agent", "send", "builder-1", "ticket 41 is yours: https://github.com/me/tidy/issues/41", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("send --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); strings.Count(c, "new-session -d -s tidy_builder-1") != 1 || !strings.Contains(c, "ticket 41 is yours") {
		t.Errorf("the woken start does not carry the note:\n%s", c)
	}
	wokenLedger(t, env)
	if r := run("agent", "send", "--held", "builder-1", "--dry-run"); r.Code != 0 || !strings.Contains(r.Out(), "nothing is held for builder-1") {
		t.Errorf("the note it started with is still held: exit %d:\n%s", r.Code, r.Out())
	}

	// No hook runs here to take the note, so send's wait for one is cut
	// from 5 s to what still shows the note was not taken. Idle at
	// its prompt, it is parked, and the next round resumes it with the note:
	// nobody runs a second command for it.
	env["SKEIN_SEND_WAIT"] = "300ms"
	if r := run("agent", "send", "builder-1", "and ticket 42", "--apply"); r.Code != 0 || !parkedForTheNote(r.Out()) {
		t.Fatalf("a send to it running, whose hook takes nothing: exit %d:\n%s", r.Code, r.Out())
	}
	delete(env, "SKEIN_SEND_WAIT")
	if c := calls(t, env); strings.Count(c, "new-session -d -s tidy_builder-1") != 1 {
		t.Errorf("a send to a running agent started it again at once:\n%s", c)
	}
	if r := run("fleet", "start", "--apply"); r.Code != 0 {
		t.Fatalf("the next round: exit %d:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); strings.Count(c, "new-session -d -s tidy_builder-1") != 2 || !strings.Contains(c[strings.LastIndex(c, "new-session -d -s tidy_builder-1"):], "and ticket 42") {
		t.Errorf("the round did not resume the parked agent with the note its hook did not take:\n%s", c)
	}

	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	if r := run("agent", "stop", "builder-1", "--apply", "--wait", "20s"); r.Code != 0 {
		t.Fatalf("stop: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "send", "builder-1", "ticket 43", "--apply"); r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "not woken") || !strings.Contains(r.Out(), "waits in its inbox") {
		t.Fatalf("a send to a stopped agent: exit %d:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); strings.Count(c, "new-session -d -s tidy_builder-1") != 2 {
		t.Errorf("a message woke what a stop held down:\n%s", c)
	}
	if r := run("agent", "start", "builder-1", "--apply"); r.Code != 0 {
		t.Fatalf("start: exit %d:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); strings.Count(c, "new-session -d -s tidy_builder-1") != 3 || !strings.Contains(c, "ticket 43") {
		t.Errorf("start does not carry the notes held while it was stopped:\n%s", c)
	}
}

// wokenLedger holds the ledger of a note that woke its agent to a sent
// line with the note's ticket and not its text, and a started line
// that names its session, so the work goes on that session.
func wokenLedger(t *testing.T, env map[string]string) {
	t.Helper()
	ledger := enginetest.Ledger(t, env, "tidy")
	if !strings.Contains(ledger, `"action":"sent"`) || strings.Contains(ledger, "ticket 41") {
		t.Errorf("the ledger holds no sent line, or the note's text:\n%s", ledger)
	}
	if !regexp.MustCompile(`"action":"sent".*"ticket":"me/tidy#41"`).MatchString(ledger) ||
		!regexp.MustCompile(`"action":"started".*"session":"[0-9a-f-]{36}"`).MatchString(ledger) {
		t.Errorf("the ledger names no ticket for the note, or no session for its start:\n%s", ledger)
	}
}

// Through the binary against the fake tmux: a lead's SendMessage to
// an on-demand builder that is not running is denied by skein's PreToolUse
// hook, held in the builder's inbox with a sent line, and the next up
// --apply starts the builder with it as its first prompt.
//
// What it costs when this fails: agents talk with SendMessage, which
// reaches only a session that runs, so a ticket sent to an asleep builder
// goes nowhere and the night stalls.
func TestALeadsSendMessageToAnAsleepBuilderStartsItWithTheMessage(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	onDemand := strings.Replace(string(b), `repo = "me/tidy" }`, `repo = "me/tidy", start = "on-demand" }`, 1)
	if err := os.WriteFile(roster, []byte(onDemand), 0o600); err != nil {
		t.Fatal(err)
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder-1"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}

	lead := map[string]string{"SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "hub"}
	for k, v := range env {
		if _, ok := lead[k]; !ok {
			lead[k] = v
		}
	}
	r, _ := untilDenied(hookAttempts, func() clitest.Result {
		return clitest.RunStdin(t, dir, lead, `{"hook_event_name":"PreToolUse","tool_name":"SendMessage","tool_use_id":"tu1","tool_input":{"to":"builder-1","message":"ticket 41 is yours"}}`,
			"hook", "claude", "PreToolUse")
	})
	if r.Code != 0 || !strings.Contains(r.Stdout, `"permissionDecision":"deny"`) || !strings.Contains(r.Stdout, "held for builder-1; skein wakes it") {
		t.Fatalf("the lead's SendMessage: exit %d:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); strings.Contains(c, "new-session") {
		t.Fatalf("the hook started something:\n%s", c)
	}

	if r := run("fleet", "start", "--apply"); r.Code != 0 {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); strings.Count(c, "new-session -d -s tidy_builder-1") != 1 || !strings.Contains(c, "ticket 41 is yours") {
		t.Errorf("the start does not carry the held message:\n%s", c)
	}
}

// hookAttempts bounds the lead's hook call in the test above.
const hookAttempts = 4

// untilDenied makes call, which runs the PreToolUse hook, until it answers a
// deny or attempts calls were made, and gives the last result and how many
// calls it made. The hook fails open on an engine answer that comes too near
// its limit (R9) and nothing is held then, so a loaded runner's late answer is
// asked again; a hook that never denies is still failed, after attempts.
func untilDenied(attempts int, call func() clitest.Result) (clitest.Result, int) {
	var r clitest.Result
	for n := 1; ; n++ {
		if r = call(); strings.Contains(r.Stdout, `"permissionDecision":"deny"`) || n >= attempts {
			return r, n
		}
	}
}

// A hook that never denies is asked attempts times and then given up on, so
// the retry above can not hide a hook that is broken.
//
// What it costs when this fails: the test above waits for ever on a hook that
// answers nothing, or hides it.
func TestAHookThatNeverDeniesIsAskedOnlyTheAttemptsAndGivenUpOn(t *testing.T) {
	t.Parallel()
	calls := 0
	r, n := untilDenied(hookAttempts, func() clitest.Result { calls++; return clitest.Result{} })
	if n != hookAttempts || calls != hookAttempts || strings.Contains(r.Stdout, "deny") {
		t.Errorf("a hook that never denies: %d calls reported, %d made, want %d", n, calls, hookAttempts)
	}
	calls = 0
	if _, n := untilDenied(hookAttempts, func() clitest.Result {
		calls++
		if calls < 3 {
			return clitest.Result{}
		}
		return clitest.Result{Stdout: `{"permissionDecision":"deny"}`}
	}); n != 3 || calls != 3 {
		t.Errorf("a hook that answers late: %d calls reported, %d made, want 3", n, calls)
	}
}

// parkedForTheNote is whether a send whose hook took nothing says why the
// note stayed held and that skein parked the agent for its next round, and
// names no second command.
func parkedForTheNote(out string) bool {
	return strings.Contains(out, "has not delivered") && strings.Contains(out, "hook is not loaded") &&
		strings.Contains(out, "the fleet's next round resumes it with them") && !strings.Contains(out, "release builder-1")
}
