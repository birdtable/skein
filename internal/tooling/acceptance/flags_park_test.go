package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// parkFlagRows are the rows that need no fleet: assign is declared and not built, so it refuses
// whatever it is given, with no roster read, exit 1 (cmd.NotBuilt).
var parkFlagRows = []flagRow{
	{name: "assign is not built", args: []string{"assign", "builder", "41", "--apply"}, flags: []string{"--apply"},
		code: 1, stdout: []string{"skein assign is not built"}},
}

// assign's refusal holds through the binary.
//
// What it costs when this fails: a lead's skein assign --apply looks recorded, and nothing is.
func TestAssignIsRefusedAsItsRowSays(t *testing.T) {
	t.Parallel()
	runFlagRows(t, parkFlagRows)
}

// holdNotes appends notes to agent's inbox as held for it, in the order given, each a minute
// after the one before: the order they arrived in, as send appends them.
func holdNotes(t *testing.T, env map[string]string, agent string, texts ...string) {
	t.Helper()
	inbox := filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "agents", agent, "inbox.jsonl")
	if err := os.MkdirAll(filepath.Dir(inbox), 0o700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for i, text := range texts {
		at := time.Now().Add(-time.Duration(len(texts)-i) * time.Minute).UTC().Format(time.RFC3339)
		fmt.Fprintf(&b, `{"id":"send-0000000%d","at":%q,"from":"hub","text":%q}`+"\n", i, at, text)
	}
	if err := os.WriteFile(inbox, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// busy sets the fake runtime's list to say every session is working, not idle at its prompt.
func busy(t *testing.T, env map[string]string) {
	t.Helper()
	p := filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-agents.json")
	b, err := os.ReadFile(p) //nolint:gosec // the test's own fake
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.ReplaceAll(string(b), `"idle"`, `"busy"`)), 0o600); err != nil {
		t.Fatal(err)
	}
}

// park, release and open as rows, each on a fleet of its own whose builder runs idle in
// the fake tmux (heldAndDeclared):
//   - park closes an idle agent and keeps its worktree;
//   - park refuses a working one, ending refused, and leaves it running;
//   - a dry park says what it would close and closes and writes nothing in skein's state (the
//     index, the reads' cache, aside);
//   - release starts a down agent with its held notes, the oldest first: the order they
//     arrived in its inbox;
//   - release with nothing held says so;
//   - release of an agent the roster does not declare ends usage;
//   - open prints the line that attaches to the session, and runs it not.
//
// What it costs when this fails: a park mid turn throws away the turn, a dry run closes what it
// only planned, or the notes a builder wakes to arrive in the wrong order.
func TestParkReleaseAndOpenAreRows(t *testing.T) {
	t.Parallel()
	for _, r := range []struct {
		name string
		row  func(t *testing.T, env map[string]string, run func(args ...string) clitest.Result)
	}{
		{"park closes an idle agent and keeps its worktree", parkIdle},
		{"park refuses a working agent", parkWorking},
		{"a dry park closes and writes nothing", parkDry},
		{"release delivers the held notes oldest first", releaseOldestFirst},
		{"release with none held says so", releaseNone},
		{"release of an agent not in the roster is usage", releaseUnknown},
		{"open prints the attach line and runs nothing", openPrints},
	} {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			_, env, run := heldAndDeclared(t)
			r.row(t, env, run)
		})
	}
}

func parkIdle(t *testing.T, env map[string]string, run func(args ...string) clitest.Result) {
	r := run("park", "builder", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "builder is parked") {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	if !strings.Contains(calls(t, env), "kill-session -t =tidy_builder") {
		t.Errorf("the session was not closed:\n%s", calls(t, env))
	}
	wt := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder")
	if _, err := os.Stat(filepath.Join(wt, ".git")); err != nil {
		t.Errorf("the worktree is not kept: %v", err)
	}
}

func parkWorking(t *testing.T, env map[string]string, run func(args ...string) clitest.Result) {
	busy(t, env)
	r := run("park", "builder", "--apply")
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "builder is left running: it is working, not idle at its prompt") {
		t.Fatalf("exit %d, want refused leaving it running:\n%s", r.Code, r.Out())
	}
	if strings.Contains(calls(t, env), "kill-session") {
		t.Errorf("a working session was closed:\n%s", calls(t, env))
	}
}

// stateWithoutIndex is tree of skein's state folder less the index, which every command that
// reads feeds (a cache of what was read, not what the command changed).
func stateWithoutIndex(t *testing.T, env map[string]string) map[string]string {
	t.Helper()
	m := tree(t, filepath.Join(env["XDG_STATE_HOME"], "skein"))
	for p := range m {
		if strings.HasPrefix(p, "index"+string(filepath.Separator)) {
			delete(m, p)
		}
	}
	return m
}

func parkDry(t *testing.T, env map[string]string, run func(args ...string) clitest.Result) {
	enginetest.Settled(t, env)
	before := stateWithoutIndex(t, env)
	r := run("park", "builder")
	if r.Code != 0 || !strings.Contains(r.Out(), "would park       builder") || !strings.Contains(r.Out(), "dry run, nothing closed") {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	var wrote []string
	for p, sum := range stateWithoutIndex(t, env) {
		if before[p] != sum {
			wrote = append(wrote, p)
		}
	}
	if len(wrote) != 0 || strings.Contains(calls(t, env), "kill-session") {
		t.Errorf("a dry park wrote %v, or closed:\n%s", wrote, calls(t, env))
	}
}

func releaseOldestFirst(t *testing.T, env map[string]string, run func(args ...string) clitest.Result) {
	if r := run("park", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("park: exit %d:\n%s", r.Code, r.Out())
	}
	holdNotes(t, env, "builder", "the older note", "the newer note")
	r := run("release", "builder", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "woken: 2 notes are held in its inbox") {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	c := calls(t, env)
	start := strings.LastIndex(c, "new-session -d -s tidy_builder")
	older, newer := strings.Index(c[max(start, 0):], "the older note"), strings.Index(c[max(start, 0):], "the newer note")
	if start < 0 || older < 0 || newer < 0 || newer < older {
		t.Errorf("the start's prompt, older note at %d and newer at %d, want both and the older first:\n%s", older, newer, c[max(start, 0):])
	}
}

func releaseNone(t *testing.T, _ map[string]string, run func(args ...string) clitest.Result) {
	if r := run("release", "builder", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "nothing is held for builder") {
		t.Errorf("exit %d:\n%s", r.Code, r.Out())
	}
}

func releaseUnknown(t *testing.T, _ map[string]string, run func(args ...string) clitest.Result) {
	if r := run("release", "ghost", "--apply"); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Out(), "tidy declares no agent called ghost") {
		t.Errorf("exit %d, want usage:\n%s", r.Code, r.Out())
	}
}

func openPrints(t *testing.T, env map[string]string, run func(args ...string) clitest.Result) {
	r := run("open", "builder")
	if r.Code != 0 || !strings.Contains(r.Out(), "tmux attach-session -t '=tidy_builder'") {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); strings.Contains(c, "attach-session") || strings.Count(c, "new-session") != 1 {
		t.Errorf("open ran a session command:\n%s", c)
	}
}
