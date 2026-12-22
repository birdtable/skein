package claudebg

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The launcher's runner runs claude and nothing else, whatever leads the
// argv: another program, or one behind env words, is refused before
// anything starts, and so are env words that are not a folder, a variable
// and a command.
//
// What it costs when this fails: a handle or a config value that reaches an
// argv runs a program of its choosing with skein's rights (R8).
func TestTheRunnerRunsClaudeAndNothingElse(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	for _, c := range []struct {
		argv []string
		want error
	}{
		{nil, ErrNotClaude},
		{[]string{"tmux", "kill-server"}, ErrNotClaude},
		{[]string{envWord, "A=1", "sh", "-c", "true"}, ErrNotClaude},
		{[]string{envWord, "-C", h.home, "claude-other"}, ErrNotClaude},
		{[]string{envWord, "A=1"}, ErrEnvWords},
		{[]string{envWord, "-i", Name, "agents", "--json"}, ErrEnvWords},
		{[]string{envWord, "-C"}, ErrEnvWords},
		{[]string{envWord, "-u", "", Name}, ErrEnvWords},
	} {
		if out, err := Exec(t.Context(), c.argv); !errors.Is(err, c.want) || out != nil {
			t.Errorf("%q: %q, %v; want %v", c.argv, out, err, c.want)
		}
	}
	if ran := h.calls(t); len(ran) != 0 {
		t.Fatalf("a refused argv still ran the stand-in: %q", ran)
	}
	out, err := Exec(t.Context(), []string{envWord, "A=1", Name, "agents", "--json"})
	if err != nil || strings.TrimSpace(string(out)) != "[]" {
		t.Errorf("claude behind env words: %q, %v; want its list", out, err)
	}
	if ran := h.calls(t); len(ran) != 1 || ran[0] != "agents --json" {
		t.Errorf("the stand-in was called as %q, want the one call without its env words", ran)
	}
}

// Under go test the runner runs only the program SKEIN_CLAUDE names, by an
// absolute path, and never looks for the machine's own claude.
//
// What it costs when this fails: a test starts a real background session
// on the machine it runs on, on a person's account.
func TestATestNeverRunsTheMachinesClaude(t *testing.T) {
	t.Setenv("SKEIN_CLAUDE", "")
	if _, err := Exec(t.Context(), []string{Name, "agents", "--json"}); !errors.Is(err, ErrClaudeInTest) {
		t.Errorf("with no SKEIN_CLAUDE: %v, want ErrClaudeInTest", err)
	}
	t.Setenv("SKEIN_CLAUDE", "claude")
	if _, err := Exec(t.Context(), []string{Name, "agents", "--json"}); err == nil || !strings.Contains(err.Error(), "not an absolute path") {
		t.Errorf("a relative SKEIN_CLAUDE: %v, want it refused", err)
	}
}

// The env words are the child's folder and environment: -C is where claude
// runs, NAME=value is added to skein's own environment, and -u takes a
// name out. A command without them runs in skein's folder with skein's
// environment as it is.
//
// What it costs when this fails: a background session starts in skein's
// folder and not the agent's worktree, or without the binding variables
// its hooks read, and on Windows nothing starts at all, for want of an env
// program.
func TestTheEnvWordsAreTheChildsFolderAndEnvironment(t *testing.T) {
	h := onTheFake(t)
	dir := isolate.TempDir(t)
	t.Setenv("CLAUDEBG_TAKEN_OUT", "was here")
	argv := []string{envWord, "-C", dir, "-u", "CLAUDEBG_TAKEN_OUT", "CLAUDEBG_ADDED=a b", "FAKE_CLAUDE_BG_ID=moved", Name, "--bg", "--name=moved"}
	if _, err := Exec(t.Context(), argv); err != nil {
		t.Fatal(err)
	}
	h.plant(t, "", "plain", "plain")
	var moved, plain struct{ Cwd string }
	for key, into := range map[string]any{"moved": &moved, "plain": &plain} {
		if err := json.Unmarshal([]byte(h.in(t, key, "session.json")), into); err != nil {
			t.Fatal(err)
		}
	}
	if !sameFolder(moved.Cwd, dir) || sameFolder(plain.Cwd, dir) {
		t.Errorf("with -C %s the session ran in %s, and without it in %s", dir, moved.Cwd, plain.Cwd)
	}
	env := "\n" + h.in(t, "moved", "environ")
	if !strings.Contains(env, "\nCLAUDEBG_ADDED=a b\n") || strings.Contains(env, "\nCLAUDEBG_TAKEN_OUT=") {
		t.Errorf("the session's environment holds what -u took out, or lacks what was added:%s", env)
	}
	if env := "\n" + h.in(t, "plain", "environ"); !strings.Contains(env, "\nCLAUDEBG_TAKEN_OUT=was here\n") || strings.Contains(env, "CLAUDEBG_ADDED") {
		t.Errorf("a command with no env words did not run with skein's environment as it is:%s", env)
	}
}

// A command that exits non-zero comes back as an ExitError with its status
// and what it printed, which the close reads to tell a session claude does
// not hold from a claude that failed.
//
// What it costs when this fails: a start in an untrusted folder fails
// without claude's own words, and a close of a session already gone is an
// error.
func TestAFailedCommandKeepsItsStatusAndItsWords(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	onTheFake(t)
	_, err := Exec(t.Context(), []string{Name, "stop", "0a0a0a0a"})
	if e, ok := errors.AsType[*ExitError](err); !ok || e.ExitCode() != 1 || !strings.Contains(e.Stderr, noSession) {
		t.Fatalf("a stop of no session: %v, want exit 1 in claude's words", err)
	}
	if !strings.Contains(err.Error(), "No session matching '0a0a0a0a'") {
		t.Errorf("the error does not say what claude said: %v", err)
	}
}

// claude --bg leaves a supervisor behind, and one that still holds the
// streams claude printed on does not cost the start its answer: the run
// reads what was printed once claude itself has exited. The test binary
// plays both, the claude that exits and the child it leaves.
//
// What it costs when this fails: every start is reported failed while its
// session runs, unrecorded, and the next round starts the agent again.
func TestAStartIsNotLostToAChildThatHoldsItsStreams(t *testing.T) {
	t.Parallel()
	out, err := run(t.Context(), testBinary(t), around{}, []string{Name, leavesArg, heldChild(t)}, ExecTimeout, ExecMaxOutput)
	if m := backgrounded.FindSubmatch(out); err != nil || m == nil || string(m[1]) != "0a1b2c3d" {
		t.Fatalf("a claude whose child holds its streams: %q, %v; want its backgrounded line", out, err)
	}
}
