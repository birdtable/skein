package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// parkFlagRows are the rows that need no fleet: assign is declared and not built, so it refuses
// whatever it is given, with no roster read, exit 1 (cmd.NotBuilt).
var parkFlagRows = []flagRow{
	{name: "assign is not built", args: []string{"assign", "builder", "41", "--apply"}, flags: []string{"--apply"},
		code: 1, stdout: []string{"skein assign is not built"}},
	{name: "park refuses a wait that is no duration", args: []string{"agent", "pause", "builder", "--wait", "soon", "--dry-run"}, flags: []string{"--wait"},
		code: 2, stderr: []string{"soon"}},
	{name: "pause takes names or a team", args: []string{"agent", "pause", "builder", "--team", "core", "--dry-run"}, flags: []string{"--team"},
		code: 2, stderr: []string{"pause takes agents' names or --team, not both"}},
	{name: "start takes names or a team", args: []string{"agent", "start", "builder", "--team", "core", "--dry-run"}, flags: []string{"--team"},
		code: 2, stderr: []string{"start takes agents' names or --team, not both"}},
}

// assign's refusal holds through the binary.
//
// What it costs when this fails: a lead's skein assign --apply looks recorded, and nothing is.
func TestAssignIsRefusedAsItsRowSays(t *testing.T) {
	t.Parallel()
	runFlagRows(t, parkFlagRows)
}

// holdNotes holds notes in agent's inbox, in the order given, each a minute after the one
// before: the order they arrived in, as send holds them.
func holdNotes(t *testing.T, env map[string]string, agent string, texts ...string) {
	t.Helper()
	notes := make([]spec.HeldNote, 0, len(texts))
	for i, text := range texts {
		at := time.Now().Add(-time.Duration(len(texts)-i) * time.Minute).UTC()
		notes = append(notes, spec.HeldNote{ID: fmt.Sprintf("send-0000000%d", i), At: at, From: "hub", Text: text})
	}
	enginetest.Hold(t, env, "tidy", agent, notes...)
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
	r := run("agent", "pause", "builder-1", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "builder-1 is paused") {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	if !strings.Contains(calls(t, env), "kill-session -t =tidy_builder-1") {
		t.Errorf("the session was not closed:\n%s", calls(t, env))
	}
	wt := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder-1")
	if _, err := os.Stat(filepath.Join(wt, ".git")); err != nil {
		t.Errorf("the worktree is not kept: %v", err)
	}
}

func parkWorking(t *testing.T, env map[string]string, run func(args ...string) clitest.Result) {
	busy(t, env)
	r := run("agent", "pause", "builder-1", "--apply")
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "builder-1 is left running: it is working, not idle at its prompt") {
		t.Fatalf("exit %d, want refused leaving it running:\n%s", r.Code, r.Out())
	}
	if strings.Contains(calls(t, env), "kill-session") {
		t.Errorf("a working session was closed:\n%s", calls(t, env))
	}
}

func parkDry(t *testing.T, env map[string]string, run func(args ...string) clitest.Result) {
	enginetest.Settled(t, env)
	before := tree(t, env["XDG_STATE_HOME"])
	r := run("agent", "pause", "builder-1", "--dry-run")
	if r.Code != 0 || !strings.Contains(r.Out(), "would pause      builder-1") || !strings.Contains(r.Out(), "dry run, nothing closed") {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	// the Engine's rounds write beside the dry run
	after := tree(t, env["XDG_STATE_HOME"])
	dropRounds(before)
	dropRounds(after)
	var wrote []string
	for p, sum := range after {
		if before[p] != sum {
			wrote = append(wrote, p)
		}
	}
	if len(wrote) != 0 || strings.Contains(calls(t, env), "kill-session") {
		t.Errorf("a dry park wrote %v, or closed:\n%s", wrote, calls(t, env))
	}
}

func releaseOldestFirst(t *testing.T, env map[string]string, run func(args ...string) clitest.Result) {
	if r := run("agent", "pause", "builder-1", "--apply"); r.Code != 0 {
		t.Fatalf("park: exit %d:\n%s", r.Code, r.Out())
	}
	holdNotes(t, env, "builder-1", "the older note", "the newer note")
	r := run("agent", "send", "--held", "builder-1", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "woken: 2 notes are held in its inbox") {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	c := calls(t, env)
	start := strings.LastIndex(c, "new-session -d -s tidy_builder-1")
	older, newer := strings.Index(c[max(start, 0):], "the older note"), strings.Index(c[max(start, 0):], "the newer note")
	if start < 0 || older < 0 || newer < 0 || newer < older {
		t.Errorf("the start's prompt, older note at %d and newer at %d, want both and the older first:\n%s", older, newer, c[max(start, 0):])
	}
}

func releaseNone(t *testing.T, _ map[string]string, run func(args ...string) clitest.Result) {
	if r := run("agent", "send", "--held", "builder-1", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "nothing is held for builder-1") {
		t.Errorf("exit %d:\n%s", r.Code, r.Out())
	}
}

func releaseUnknown(t *testing.T, _ map[string]string, run func(args ...string) clitest.Result) {
	if r := run("agent", "send", "--held", "ghost", "--apply"); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Out(), "tidy declares no agent called ghost") {
		t.Errorf("exit %d, want usage:\n%s", r.Code, r.Out())
	}
}

func openPrints(t *testing.T, env map[string]string, run func(args ...string) clitest.Result) {
	r := run("agent", "attach", "builder-1")
	if r.Code != 0 || !strings.Contains(r.Out(), "tmux attach-session -t '=tidy_builder-1'") {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); strings.Contains(c, "attach-session") || strings.Count(c, "new-session") != 1 {
		t.Errorf("open ran a session command:\n%s", c)
	}
}
