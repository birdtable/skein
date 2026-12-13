package journey

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// A developer's first days with skein, through the binary: each part is one
// thing they do, as far as skein does it today. The runtime and tmux are the
// stand-ins, so nothing is signed in to and no token is spent.
//
// What it costs when this fails: someone new gets no agent running, or
// cannot stop it without losing work, or cannot add the next one.
func TestFirstRun(t *testing.T) {
	t.Parallel()
	j := New(t)
	agent := func(name string) string { return filepath.Join(j.Data(), "tidy", "agents", name) }
	// the worktrees the starts find, each with a pushed branch; made here, since a part's folders go with it
	for _, name := range []string{"builder", "scout", "second", "reviewer"} {
		clitest.Pushed(t, agent(name))
	}
	j.Part("init",
		Cmd("init", "--project", "tidy", "--repo", "me/tidy").Exits(0).Says("would write      skein.toml  1 agent (builder)"),
		Do("the dry run wrote nothing", func(j *Journey) error { return absent(filepath.Join(j.Dir, "skein.toml")) }),
		Cmd("init", "--project", "tidy", "--repo", "me/tidy", "--apply").Exits(0).Says("wrote skein.toml"),
	)
	j.Part("start",
		Cmd("setup", "--apply").Exits(0),
		Cmd("up").Exits(0).Says("would start      builder", "dry run, nothing started"),
		Cmd("up", "--apply").Exits(0).Says("started 1").Ledgers(`"action":"started"`),
		Cmd("status").Exits(0).Says("idle"),
	)
	j.Part("working",
		reports("idle", "busy"),
		within("working"),
	)
	j.Part("stand-down",
		reports("busy", "idle"),
		Do("the agent's hooks answer", func(j *Journey) error {
			j.T().Cleanup(clitest.ClaudeHooks(j.T(), j.Env, "tidy"))
			return nil
		}),
		Cmd("stop", "builder", "--apply", "--wait", "20s").Exits(0).Says("stood down clean").Ledgers("closed: stood down clean"),
	)
	j.Part("add-agents",
		Do("the roster's cap makes room", func(j *Journey) error {
			roster := filepath.Join(j.Dir, "skein.toml")
			b, err := os.ReadFile(roster)
			if err != nil {
				return err
			}
			return os.WriteFile(roster, []byte(strings.Replace(string(b), "cap      = 1", "cap      = 4", 1)), 0o600)
		}),
		Cmd("add", "scout", "--kind", "builder", "--apply").Exits(0),
		Cmd("add", "second", "--kind", "builder", "--apply").Exits(0),
		Cmd("add", "reviewer", "--kind", "reviewer", "--apply").Exits(0),
		Cmd("up", "--apply").Exits(0).Says("started 4"),
	)
}

// reports has the runtime's own list say now, where it said was: what
// status reads of an agent at work (R5).
func reports(was, now string) Step {
	return Do("the runtime reports "+now, func(j *Journey) error {
		list := filepath.Join(j.Env["CLAUDE_CONFIG_DIR"], "fake-agents.json")
		b, err := os.ReadFile(list)
		if err != nil {
			return err
		}
		was, now := `"status": "`+was+`"`, `"status": "`+now+`"`
		if !strings.Contains(string(b), was) {
			return fmt.Errorf("the runtime's list does not say %s: %s", was, b)
		}
		return os.WriteFile(list, []byte(strings.ReplaceAll(string(b), was, now)), 0o600)
	})
}

// absent is an error when path is there.
func absent(path string) error {
	if _, err := os.Stat(path); err == nil {
		return os.ErrExist
	}
	return nil
}

// within has status say want before the Engine's reading of the fleet is
// past its limit: status shows a reading that young as it is, and the
// runtime's report changed after it was built, with no command between.
func within(want string) Step {
	return Do("status says "+want+" within "+spec.ReadingStaleAfter.String(), func(j *Journey) error {
		var out string
		for end := time.Now().Add(spec.ReadingStaleAfter + 5*time.Second); time.Now().Before(end); {
			r := clitest.RunIn(j.T(), j.Dir, j.Env, "status")
			if out = r.Out(); r.Code == 0 && strings.Contains(out, want) {
				return nil
			}
			select {
			case <-j.T().Context().Done():
				return j.T().Context().Err()
			case <-time.After(250 * time.Millisecond):
			}
		}
		return fmt.Errorf("status did not say %q within %s:\n%s", want, spec.ReadingStaleAfter, out)
	})
}
