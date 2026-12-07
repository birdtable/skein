package journey

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// firstStart is the longest a person new to skein may wait from init to
// their first agent running.
const firstStart = time.Minute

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
	began := time.Now()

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
	if took := time.Since(began); !t.Failed() && took > firstStart {
		t.Errorf("from init to the first agent running took %s, over %s", took.Round(time.Second), firstStart)
	}
	j.Part("working",
		reports("idle", "busy"),
		Cmd("status").Exits(0).Says("working"),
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
