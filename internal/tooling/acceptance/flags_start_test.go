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
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "builder"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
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
	r := run("agent", "start", "builder", "--dry-run")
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
	if r := run("agent", "start", "builder", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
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
	if r := run("agent", "start", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("start: exit %d:\n%s", r.Code, r.Out())
	}
	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	hadATurn(t, env, "tidy", "builder", filepath.Join(agents, "builder"))
	if r := run("agent", "stop", "builder", "--apply", "--wait", "20s"); r.Code != 0 {
		t.Fatalf("stop: exit %d:\n%s", r.Code, r.Out())
	}
	plain := run("agent", "start", "builder", "--dry-run")
	if plain.Code != 0 || !strings.Contains(plain.Out(), "resume     builder") {
		t.Fatalf("a plain start of an agent with a conversation: exit %d, want a resume:\n%s", plain.Code, plain.Out())
	}
	dry := run("agent", "start", "builder", "--fresh", "--dry-run")
	if dry.Code != 0 || strings.Contains(dry.Out(), "resume     builder") || !strings.Contains(dry.Out(), "would start      builder") {
		t.Errorf("start --fresh's dry run: exit %d, want a start and no resume:\n%s", dry.Code, dry.Out())
	}
	fresh := run("agent", "start", "builder", "--fresh", "--apply")
	if fresh.Code != 0 || strings.Contains(fresh.Out(), "resume     builder") || !strings.Contains(fresh.Out(), "start      builder") {
		t.Errorf("start --fresh --apply: exit %d, want a start and no resume:\n%s", fresh.Code, fresh.Out())
	}
}

// Start's refusals, each before anything is touched: --branch waits for
// worktrees, --account names a label no home matches, and an agent the
// roster does not declare is a usage error that says when the name is a kind.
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
		{"--branch is not built", []string{"agent", "start", "builder", "--branch", "x", "--dry-run"}, 1, []string{"--branch waits for skein to make worktrees"}},
		{"--account no home matches", []string{"agent", "start", "builder", "--account", "nope", "--dry-run"}, ending.Code(ending.Refused), []string{`no config home is that account: "nope"`}},
		{"an agent the roster does not declare", []string{"agent", "start", "ghost", "--dry-run"}, ending.Code(ending.Usage), []string{"tidy declares no agent called ghost"}},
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
	if r := run("agent", "start", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("start builder: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "add", "hub", "--kind", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("add: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(agents, "hub"))
	if err := os.MkdirAll(filepath.Join(env["XDG_CONFIG_HOME"], "skein"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml"), enginetest.Machine("cap = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("agent", "start", "hub"); r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "hub is queued 1st: cap 1 reached (1 running)") {
		t.Errorf("start hub: exit %d, want refused and the cap's place:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "start", "hub", "--dry-run"); r.Code != 0 || !strings.Contains(r.Out(), "nothing started: hub would be queued: cap 1 reached (1 running)") {
		t.Errorf("start hub --dry-run: exit %d, want 0 and the cap:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "start", "hub", "--json", "--dry-run"); r.Code != 0 || !strings.Contains(r.Stdout, `"guard": "cap"`) {
		t.Errorf("start hub --json --dry-run: exit %d, want 0 and the cap as the guard:\n%s", r.Code, r.Out())
	}

	env["SKEIN_CLAUDE"] = "/nonexistent/claude"
	for _, args := range [][]string{{"agent", "start", "hub", "--dry-run"}, {"agent", "start", "hub", "--apply"}} {
		r := run(args...)
		if r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), "claude's session list is unread") {
			t.Errorf("%v with claude unread: exit %d, want failed:\n%s", args, r.Code, r.Out())
		}
	}
}
