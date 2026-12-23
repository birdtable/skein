package acceptance

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// heldAndDeclared is a fleet whose builder runs in the fake tmux and whose
// hub is declared, cap 3, both folders ready.
func heldAndDeclared(t *testing.T) (string, map[string]string, func(args ...string) clitest.Result) {
	t.Helper()
	dir, env, run := unkeptFleetMachine(t)
	env["SKEIN_SEND_WAIT"] = "0"   // no hook here takes a note, and the worker reads this from its Engine
	env["FAKE_CLAUDE_SLEEP"] = "2" // a late list's wait, where a case writes late in fake-mode; the worker reads it too
	enginetest.Start(t, dir, env)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "builder-1"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "add", "hub", "--kind", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("add: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	if err := os.WriteFile(roster, []byte(strings.Replace(string(b), "cap      = 1", "cap      = 3", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	pushed(t, filepath.Join(agents, "hub"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup for hub: exit %d:\n%s", r.Code, r.Out())
	}
	return dir, env, run
}

// With claude missing, or failing, the builder tmux holds is
// left with its state unread, the hub is refused with what could not be
// read, and plan, up, its dry run and status end failed. No second session
// starts, and status says unknown, never idle. The same fleet with the list
// read plans the hub's start, so the refusal is the list's alone.
//
// What it costs when this fails: a running agent whose list can't be read
// is planned "declared, not running" and started again beside itself.
func TestAnUnreadSessionListStartsNothing(t *testing.T) {
	t.Parallel()
	_, env, run := heldAndDeclared(t)
	home := env["CLAUDE_CONFIG_DIR"]
	if r := run("fleet", "start", "-n"); r.Code != 0 || !strings.Contains(r.Out(), "would start      hub") {
		t.Fatalf("with the list read, the hub's start is planned: exit %d:\n%s", r.Code, r.Out())
	}
	fails := func() { _ = os.WriteFile(filepath.Join(home, "fake-mode"), []byte("fail"), 0o600) }
	back := func() {}
	for _, c := range []struct {
		name  string
		setup func()
	}{
		{"claude missing", func() { back = claudeGone(t, run) }},
		{"claude exits 1", func() { fails(); back() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.setup()
			nothingStarts(t, env, run)
		})
	}
	b := enginetest.Ledger(t, env, "tidy")
	refused := func(l string) bool {
		return strings.Contains(l, `"action":"refused","agent":"hub"`) && strings.Contains(l, `"reason":"claude's session list is unread`)
	}
	if !slices.ContainsFunc(lines(b), refused) {
		t.Errorf("up --apply's refusal is not in the ledger:\n%s", b)
	}
}

// claudeGone takes claude off t's machine, for the command and for the
// Engine's worker alike, and waits until fleet show says the list is unread:
// a status or a plan may answer from what the Engine read whole up to 15 s
// before, and an Engine that still has a claude goes on reading it. What it
// returns puts claude back.
func claudeGone(t *testing.T, run func(args ...string) clitest.Result) func() {
	t.Helper()
	claude := clitest.Claude(t)
	if err := os.Rename(claude, claude+".away"); err != nil {
		t.Fatal(err)
	}
	back := func() {
		if err := os.Rename(claude+".away", claude); err != nil {
			t.Error(err)
		}
	}
	const unread = "claude's session list is unread"
	var r clitest.Result
	showUntil(func(args ...string) clitest.Result { r = run(args...); return r },
		func(string) bool { return strings.Contains(r.Out(), unread) })
	if !strings.Contains(r.Out(), unread) {
		t.Errorf("claude is gone, and fleet show still says the list was read: exit %d:\n%s", r.Code, r.Out())
	}
	return back
}

// The Engine's worker lives through a round whose list is unread,
// starting nothing, and starts the hub on the first round that reads it.
//
// What it costs when this fails: one slow claude ends the overnight watch,
// or the watch starts a duplicate while it can't see.
func TestTheWatchWaitsOutAnUnreadList(t *testing.T) {
	t.Parallel()
	dir, env, run := heldAndDeclared(t)
	mode := filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-mode")
	_ = os.WriteFile(mode, []byte("fail"), 0o600)
	log := keptByTheEngine(t, dir, env, run)
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("%s did not happen:\n%s\n%s", what, log(), calls(t, env))
	}
	// One refused round: the second, a 5 s gap each, is held in-process by
	// cli/cmd's TestTheWatchStartsNothingWhileTheListStaysUnread (#975).
	until("a refused round", func() bool { return strings.Contains(log(), "refused      hub") })
	// the log holds the stop of the worker the handover replaced
	now := log()[max(strings.LastIndex(log(), "the watch started"), 0):]
	if strings.Contains(now, "the watch stopped") || strings.Contains(calls(t, env), "tidy_hub") {
		t.Fatalf("an unread round ended the watch or started the hub:\n%s", log())
	}
	_ = os.Remove(mode)
	until("the hub's start", func() bool { return strings.Contains(calls(t, env), "new-session -d -s tidy_hub") })
	if n := strings.Count(calls(t, env), "new-session"); n != 2 {
		t.Errorf("%d sessions started:\n%s", n, calls(t, env))
	}
}

// nothingStarts is one unread machine's checks: every command ends failed,
// the builder is left, the hub refused, and only the builder's session ran.
func nothingStarts(t *testing.T, env map[string]string, run func(args ...string) clitest.Result) {
	t.Helper()
	for _, args := range [][]string{{"fleet", "start", "-n"}, {"fleet", "start", "--dry-run"}, {"fleet", "start", "--apply"}} {
		r := run(args...)
		if r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), "builder-1           held by the launcher; its state is unread: ") ||
			!strings.Contains(r.Out(), "refused      hub                 claude's session list is unread: default: claude agents --json") {
			t.Errorf("%v: exit %d:\n%s", args, r.Code, r.Out())
		}
	}
	for _, args := range [][]string{{"fleet", "start", "-n", "--json"}, {"fleet", "start", "--json", "--dry-run"}} {
		if r := run(args...); r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Stdout, `"do": "refused"`) {
			t.Errorf("%v: exit %d:\n%s", args, r.Code, r.Out())
		}
	}
	r := run("fleet", "show")
	if r.Code != ending.Code(ending.Failed) || strings.Contains(r.Stdout, "idle") || strings.Count(r.Stdout, "unknown") != 2 || !strings.Contains(r.Out(), "claude's session list is unread: default:") {
		t.Errorf("status: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "show", "--json"); r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Stdout, `"noList": "claude's session list is unread`) {
		t.Errorf("status --json: exit %d:\n%s", r.Code, r.Out())
	}
	if n := strings.Count(calls(t, env), "new-session"); n != 1 {
		t.Errorf("%d sessions started, and the builder-1's was the only one:\n%s", n, calls(t, env))
	}
}
