package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// startMachine is a tidy fleet set up and not started: the fake tmux as the
// launcher, builder's folder a pushed clone, setup done.
func startMachine(t *testing.T) (map[string]string, func(args ...string) clitest.Result, string) {
	t.Helper()
	_, env, run := fleetMachine(t)
	return env, run, setUpTidy(t, env, run)
}

// setUpTidy makes the tidy fleet on a machine, builder's folder a pushed
// clone, and gives the agents' folder.
func setUpTidy(t *testing.T, env map[string]string, run func(args ...string) clitest.Result) string {
	t.Helper()
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	return agents
}

// start's dry run lists the start with its home and its account, starts
// nothing and writes no ledger line; --apply starts it (R1).
//
// What it costs when this fails: a person who looks at start's plan starts
// the agent, or --apply starts nothing and says it did.
func TestAStartIsListedWithItsHomeThenStartedByApply(t *testing.T) {
	t.Parallel()
	env, run, _ := startMachine(t)
	r := run("start", "builder")
	for _, want := range []string{"would start      builder", "home default", "account unread", "dry run, nothing started", "start builder --apply"} {
		if r.Code != 0 || !strings.Contains(r.Out(), want) {
			t.Errorf("start builder: exit %d, no %q:\n%s", r.Code, want, r.Out())
		}
	}
	if strings.Contains(calls(t, env), "new-session") {
		t.Fatalf("a dry start started a session:\n%s", calls(t, env))
	}
	if led := enginetest.Ledger(t, env, "tidy"); led != "" {
		t.Errorf("a dry start wrote the ledger:\n%s", led)
	}
	if r := run("start", "builder", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("start builder --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); !strings.Contains(c, "new-session -d -s tidy_builder") {
		t.Errorf("--apply started no session:\n%s", c)
	}
}

// --fresh starts a new session though the agent has a conversation a plain
// start resumes.
//
// What it costs when this fails: a person who asked to begin again is put
// back into the conversation that went wrong.
func TestFreshStartsANewSessionThoughAConversationExists(t *testing.T) {
	t.Parallel()
	env, run, agents := startMachine(t)
	if r := run("start", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("start: exit %d:\n%s", r.Code, r.Out())
	}
	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	hadATurn(t, env, "tidy", "builder", filepath.Join(agents, "builder"))
	if r := run("stop", "builder", "--apply", "--wait", "20s"); r.Code != 0 {
		t.Fatalf("stop: exit %d:\n%s", r.Code, r.Out())
	}
	plain := run("start", "builder")
	if plain.Code != 0 || !strings.Contains(plain.Out(), "resume     builder") {
		t.Fatalf("a plain start of an agent with a conversation: exit %d, want a resume:\n%s", plain.Code, plain.Out())
	}
	dry := run("start", "builder", "--fresh")
	if dry.Code != 0 || strings.Contains(dry.Out(), "resume     builder") || !strings.Contains(dry.Out(), "would start      builder") {
		t.Errorf("start --fresh's dry run: exit %d, want a start and no resume:\n%s", dry.Code, dry.Out())
	}
	fresh := run("start", "builder", "--fresh", "--apply")
	if fresh.Code != 0 || strings.Contains(fresh.Out(), "resume     builder") || !strings.Contains(fresh.Out(), "start      builder") {
		t.Errorf("start --fresh --apply: exit %d, want a start and no resume:\n%s", fresh.Code, fresh.Out())
	}
}

// Start's refusals, each before anything is touched: --branch waits for
// worktrees, --account names a label no home matches, --json is the
// dry run's form, and an agent the roster does not declare is a usage error
// that says when the name is a kind.
//
// What it costs when this fails: a script reads a start that did not happen
// as one that did, or a typo starts the wrong agent.
func TestStartRefusesWhatItCannotDoWithTheCodeThatSaysSo(t *testing.T) {
	t.Parallel()
	env, run, _ := startMachine(t)
	for _, c := range []struct {
		name string
		args []string
		code int
		out  []string
	}{
		{"--branch is not built", []string{"start", "builder", "--branch", "x"}, 1, []string{"--branch waits for skein to make worktrees"}},
		{"--account no home matches", []string{"start", "builder", "--account", "nope"}, ending.Code(ending.Refused), []string{`no config home is that account: "nope"`}},
		{"--json with --apply", []string{"start", "builder", "--json", "--apply"}, ending.Code(ending.Usage), []string{"--json is the plan's form"}},
		{"an agent the roster does not declare", []string{"start", "ghost"}, ending.Code(ending.Usage), []string{"tidy declares no agent called ghost"}},
	} {
		r := run(c.args...)
		if r.Code != c.code {
			t.Errorf("%s: exit %d, want %d:\n%s", c.name, r.Code, c.code, r.Out())
		}
		for _, w := range c.out {
			if !strings.Contains(r.Out(), w) {
				t.Errorf("%s: no %q:\n%s", c.name, w, r.Out())
			}
		}
	}
	if strings.Contains(calls(t, env), "new-session") {
		t.Errorf("a refused start started a session:\n%s", calls(t, env))
	}
}

// A start the cap holds is refused and says its place and the guard, in the
// human form and in --json, and a machine cap beside it changes neither: the
// cap is R4's first guard. A start while claude's list cannot be read exits
// 69 and says what was unread.
//
// What it costs when this fails: a script cannot tell a start that waits
// from one that failed, and an agent is started beside itself on a list
// nobody read.
func TestAQueuedStartSaysItsPlaceAndAnUnreadListRefusesIt(t *testing.T) {
	t.Parallel()
	env, run, agents := startMachine(t)
	if r := run("start", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("start builder: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("add", "hub", "--kind", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("add: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(agents, "hub"))
	if err := os.MkdirAll(filepath.Join(env["XDG_CONFIG_HOME"], "skein"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml"), enginetest.Machine("cap = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"start", "hub"}, {"start", "hub", "--apply"}} {
		r := run(args...)
		if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "hub is queued 1st: cap 1 reached (1 running)") {
			t.Errorf("%v: exit %d, want refused and the cap's place:\n%s", args, r.Code, r.Out())
		}
	}
	if r := run("start", "hub", "--json"); r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Stdout, `"guard": "cap"`) {
		t.Errorf("start hub --json: exit %d, want refused and the cap as the guard:\n%s", r.Code, r.Out())
	}

	// The list goes unreadable where the Engine's worker reads it too. A
	// worker whose reading of the kept fleet is young answers from it, and
	// the cap, R4's first guard, holds hub first; either way nothing starts
	// (TestAKeptStartRefusesWhenTheWorkersListGoesUnread holds the list's
	// words with room under the cap).
	if err := os.WriteFile(filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-mode"), []byte("fail"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"start", "hub"}, {"start", "hub", "--apply"}} {
		r := run(args...)
		unread := r.Code == ending.Code(ending.Failed) && strings.Contains(r.Out(), "claude's session list is unread")
		capped := r.Code == ending.Code(ending.Refused) && strings.Contains(r.Out(), "hub is queued 1st: cap 1 reached")
		if !unread && !capped || strings.Contains(calls(t, env), "new-session -d -s tidy_hub") {
			t.Errorf("%v with claude unread: exit %d, want failed on the list or queued on the cap, and no session:\n%s", args, r.Code, r.Out())
		}
	}
}
