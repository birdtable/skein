package acceptance

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/initfleet"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// fleetMachine is grown's confined machine with the fake tmux as the
// launcher, which plays an idle Claude session for every start.
func fleetMachine(t *testing.T) (string, map[string]string, func(args ...string) clitest.Result) {
	t.Helper()
	dir, env, run := unkeptFleetMachine(t)
	enginetest.Start(t, dir, env) // after the fake tmux, which its worker reads too
	return dir, env, run
}

// unkeptFleetMachine is fleetMachine with no Engine, for a case that starts
// its own or holds what skein does without one.
func unkeptFleetMachine(t *testing.T) (string, map[string]string, func(args ...string) clitest.Result) {
	t.Helper()
	dir, env, _ := ungrown(t)
	return withTmux(t, dir, env)
}

// startedOrRuns is whether r, a start of agent, says that agent runs: this
// start made it, or a round of the Engine's did first. In a fleet the Engine
// owns already, a start lifts the agent's hold and its next round starts it, so
// either may come first; a start that says neither fails.
func startedOrRuns(r clitest.Result, agent string) bool {
	return strings.Contains(r.Out(), "started 1") || strings.Contains(r.Out(), agent+" is already running, ") || strings.Contains(r.Out(), agent+"   already running, ")
}

// writtenFleet writes name's one-builder roster and run log in dir, as fleet
// init's own writer does, and nothing else: fleet init also registers the
// fleet, which starts an Engine, so a case that holds what skein does with
// none can't set up through it.
func writtenFleet(t *testing.T, dir, name, repo string) {
	t.Helper()
	p, err := initfleet.Make(initfleet.Options{Dir: dir, Project: name, Repo: repo, Pin: initfleet.DefaultPin})
	if err == nil {
		err = p.Apply()
	}
	if err != nil {
		t.Fatalf("the roster of %s: %v", name, err)
	}
}

// withTmux puts the fake tmux on the machine at dir and env.
func withTmux(t *testing.T, dir string, env map[string]string) (string, map[string]string, func(args ...string) clitest.Result) {
	t.Helper()
	tmux := standin.Place(t, t.TempDir(), "tmux")
	env["SKEIN_TMUX"] = tmux
	env["SKEIN_FAKE_TMUX_DIR"] = t.TempDir()
	run := func(args ...string) clitest.Result {
		t.Helper()
		return clitest.RunIn(t, dir, env, args...)
	}
	return dir, env, run
}

// pushed makes dir a git clone whose branch is pushed: an agent's
// worktree as setup's lines leave it. A test may run git (R8 binds what
// ships); testkit.Clean's rule holds, so a hook's GIT_DIR never leaks in.
func pushed(t *testing.T, dir string) {
	t.Helper()
	clitest.Pushed(t, dir)
}

// launchedSession is the session id agent's last start launched, as the
// fleet's database keeps it, read through the Engine's socket.
func launchedSession(t *testing.T, env map[string]string, project, agent string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	l, ok, err := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein")).Launch(ctx, project, agent)
	if err != nil || !ok || l.Session == "" {
		t.Fatalf("%s's launch: %+v, kept %v, %v", agent, l, ok, err)
	}
	return l.Session
}

// hadATurn writes the transcript of agent's last start, as Claude does at
// its first turn: the conversation a resume picks up.
func hadATurn(t *testing.T, env map[string]string, project, agent, cwd string) {
	t.Helper()
	p := transcript.Path(env["CLAUDE_CONFIG_DIR"], cwd, launchedSession(t, env, project, agent))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func calls(t *testing.T, env map[string]string) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(env["SKEIN_FAKE_TMUX_DIR"], "calls.log"))
	return string(b)
}

// T-107, an acceptance flow through the binary against the
// fake tmux and the fake claude: init, setup, a plan that changes nothing
// (R1), up --apply, status, a stop refused over unsaved work and then a
// clean one, up again; then team --cap --apply restarting the running
// agent on its own conversation, and remove of a running agent standing it
// down first, both through the same Lifecycle.
//
// What it costs when this fails: the fleet cannot be started from the
// roster, or stopped without losing work, which is how a fleet pauses.
func TestTheFleetStartsStopsAndGrowsFromTheRoster(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "builder-1"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "write") {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	hooks, err := os.ReadFile(filepath.Join(env["XDG_DATA_HOME"], "skein", "plugins", "claude", "hooks", "hooks.json"))
	if err != nil || !strings.Contains(string(hooks), `"FileChanged"`) || !strings.Contains(string(hooks), `"asyncRewake": true`) {
		t.Fatalf("the plugin: %v\n%s", err, hooks)
	}
	if r := run("fleet", "start", "-n"); r.Code != 0 || !strings.Contains(r.Out(), "would start      builder-1") {
		t.Fatalf("plan: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start", "--dry-run"); r.Code != 0 || strings.Contains(calls(t, env), "new-session") {
		t.Fatalf("a dry up started something: exit %d\n%s\n%s", r.Code, r.Out(), calls(t, env))
	}
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "1 started") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); !strings.Contains(c, "new-session -d -s tidy_builder-1") || !strings.Contains(c, "--strict-mcp-config") || !strings.Contains(c, "@skein-project tidy") {
		t.Errorf("the launch:\n%s", c)
	}
	if r := run("fleet", "show"); r.Code != 0 || !strings.Contains(r.Stdout, "idle") {
		t.Fatalf("status: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start", "-n"); r.Code != 0 {
		t.Errorf("in step: exit %d:\n%s", r.Code, r.Out())
	}

	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	wip := filepath.Join(agents, "builder-1", "wip.txt")
	_ = os.WriteFile(wip, []byte("x"), 0o600)
	if r := run("agent", "stop", "builder-1", "--apply", "--wait", "20s"); r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "builder-1   not stopped: 1 file is changed. Nothing was touched.\n") || strings.Contains(calls(t, env), "kill-session") {
		t.Fatalf("a dirty stop: exit %d:\n%s", r.Code, r.Out())
	}
	_ = os.Remove(wip)
	if r := run("agent", "stop", "builder-1", "--apply", "--wait", "20s"); r.Code != 0 || !strings.Contains(r.Out(), "stood down clean") {
		t.Fatalf("a clean stop: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "show", "--json"); r.Code != 0 || strings.Contains(r.Stdout, `"state": "idle"`) {
		t.Errorf("after the stop: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "1 started") {
		t.Fatalf("up again: exit %d:\n%s", r.Code, r.Out())
	}

	growWhileItRuns(t, dir, env, run, agents)
}

// growWhileItRuns is the flow's second half: team --cap --apply stands the
// running builder down and resumes it on its own conversation, since the
// new cap is in its config (D29); then remove of a running e2e stands it
// down before it leaves the roster.
func growWhileItRuns(t *testing.T, dir string, env map[string]string, run func(args ...string) clitest.Result, agents string) {
	t.Helper()
	pushed(t, filepath.Join(agents, "lead"))
	pushed(t, filepath.Join(agents, "e2e"))
	hadATurn(t, env, "tidy", "builder-1", filepath.Join(agents, "builder-1"))
	r := run("team", "update", "core", "--cap", "3", "--apply")
	if r.Code != 0 {
		t.Fatalf("team: exit %d:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); strings.Count(c, "kill-session -t =tidy_builder-1") != 2 || !strings.Contains(c, "--resume") {
		t.Errorf("team did not restart builder-1 on its conversation:\n%s\n%s", r.Out(), c)
	}
	// the Engine's own round may start it first, so what runs is asserted
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(calls(t, env), "new-session -d -s tidy_lead") {
		t.Fatalf("up starts the lead: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "add", "e2e", "--kind", "e2e", "--team", "core", "--apply"); r.Code != 0 {
		t.Fatalf("add: exit %d:\n%s", r.Code, r.Out())
	}
	// the Engine's own round may start it first, so what runs is asserted
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(calls(t, env), "new-session -d -s tidy_e2e") {
		t.Fatalf("up starts e2e: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "remove", "e2e", "--yes"); r.Code != 0 {
		t.Fatalf("remove a running agent: exit %d:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); !strings.Contains(c, "kill-session -t =tidy_e2e") {
		t.Errorf("remove did not stand e2e down:\n%s", c)
	}
	roster, _ := os.ReadFile(filepath.Join(dir, "skein.toml"))
	if strings.Contains(string(roster), "e2e =") {
		t.Errorf("e2e is still in the roster:\n%s", roster)
	}
	runs := enginetest.Ledger(t, env, "tidy")
	// the Engine sends a line's members in the order of their names
	for _, want := range []string{`"action":"started","agent":"builder-1"`, `"refused stop"`, `"closed: stood down clean"`, `"action":"resumed"`} {
		if !strings.Contains(runs, want) {
			t.Errorf("the ledger lacks %s:\n%s", want, runs)
		}
	}
}

// T-84 through the binary: two skein job wrappers on one slot run one
// after the other, the second says who it waits for, and a kill -9 of the
// first's command frees the slot at once.
//
// What it costs when this fails: two heavy test runs share one box, or a
// crashed run holds the box all night.
func TestTheJobSlotIsHeldForTheCommandsLife(t *testing.T) {
	t.Parallel()
	env := heavyTestMachine(t)
	env["SKEIN_PROJECT"], env["SKEIN_AGENT"] = "acme", "builder-3"
	first := clitest.Start(t, t.TempDir(), env, "job", "heavy-test", "--", "sh", "-c", "echo $$ > "+filepath.Join(env["XDG_STATE_HOME"], "pid")+"; exec sleep 30")
	pidFile := filepath.Join(env["XDG_STATE_HOME"], "pid")
	for i := 0; i < 200 && !fileHas(pidFile); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	// The listing says the rule it keeps, across projects
	if r := clitest.RunIn(t, t.TempDir(), env, "job"); r.Code != 0 || !strings.Contains(r.Stdout, "0 of 1 slots free") || !strings.Contains(r.Stdout, "acme/builder-3") ||
		!strings.Contains(r.Stdout, "in turn: e2e first, from any fleet; then whoever asked first, across every fleet") {
		t.Fatalf("job: exit %d:\n%s", r.Code, r.Out())
	}
	e2 := map[string]string{}
	for k, v := range env {
		e2[k] = v
	}
	e2["SKEIN_AGENT"], e2["SKEIN_KIND"] = "e2e", "e2e"
	second := clitest.Start(t, t.TempDir(), e2, "job", "heavy-test", "--", "sh", "-c", "exit 7")
	// the kill comes once the second has said it queues, not after a time: on a loaded box 300 ms
	// can pass before the second has started, and it would then take the free slot unqueued (#166)
	for i := 0; i < 1000 && !strings.Contains(second.Out(), "queued 1st"); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	b, _ := os.ReadFile(pidFile)
	var pid int
	_, _ = fmt.Sscan(strings.TrimSpace(string(b)), &pid)
	if pid <= 0 {
		t.Fatalf("no pid in %q", b)
	}
	_ = standin.Note(pid).Signal(os.Kill) // SIGKILL on Unix, TerminateProcess on Windows
	r := second.Wait()                    // returns only once the kill freed the slot: a slot held on would hang here, for the test's timeout to end
	if r.Code != 7 || !strings.Contains(r.Out(), "heavy-test: queued 1st, behind builder-3 (started ") || !strings.Contains(r.Out(), "; it goes first: e2e is in this job's first (in turn: e2e first, from any fleet;") {
		t.Errorf("second: exit %d:\n%s", r.Code, r.Out())
	}
	if r := first.Wait(); r.Code != 137 {
		t.Errorf("first: exit %d:\n%s", r.Code, r.Out())
	}
	// skein-engine answers a hook only for a fleet set up on this machine
	acme := isolate.TempDir(t)
	for _, args := range [][]string{{"fleet", "init", "--name", "acme", "--repo", "me/acme", "--apply"}, {"fleet", "init", "--apply"}} {
		if r := clitest.RunIn(t, acme, env, args...); r.Code != 0 {
			t.Fatalf("%s: exit %d:\n%s", args[0], r.Code, r.Out())
		}
	}
	in := `{"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_input": {"command": "npm test"}}`
	if r := clitest.RunStdin(t, t.TempDir(), env, in, "hook", "claude", "PreToolUse"); r.Code != 0 || !strings.Contains(r.Stdout, `"permissionDecision":"deny"`) || !strings.Contains(r.Stdout, "job heavy-test -- npm test") {
		t.Errorf("hook: exit %d:\n%s", r.Code, r.Out())
	}
	if r := clitest.RunStdin(t, t.TempDir(), env, "not json", "hook", "claude", "PreToolUse"); r.Code != 0 || r.Stdout != "" {
		t.Errorf("a hook that cannot read fails open: exit %d:\n%s", r.Code, r.Out())
	}
}

func fileHas(p string) bool {
	b, err := os.ReadFile(p)
	return err == nil && len(strings.TrimSpace(string(b))) > 0
}

// The binary: stop --all over a team of three, the builder's
// tree holding a file not committed. The dry run names it and asks nothing;
// --apply asks all three at once, closes the two that are clean, the e2e
// before the lead it reports to, and refuses the builder with what is
// unsaved, refused, in one summary; each step is in the ledger.
//
// What it costs when this fails: standing the fleet down is a loop of stop
// NAME a person types, one stand-down of minutes after another, or a lead
// closed while its reports still save their work.
func TestStopAllStandsTheFleetDownLeavesFirst(t *testing.T) {
	t.Parallel()
	_, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--agents", "3", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	for _, a := range []string{"lead", "builder-1", "e2e"} {
		pushed(t, filepath.Join(agents, a))
	}
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	for range 3 {
		if r := run("fleet", "start", "--apply"); r.Code != 0 {
			t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
		}
	}
	if c := calls(t, env); strings.Count(c, "new-session") != 3 {
		t.Fatalf("the team did not start:\n%s", c)
	}
	_ = os.WriteFile(filepath.Join(agents, "builder-1", "wip.txt"), []byte("x"), 0o600)

	r := run("fleet", "stop", "--dry-run")
	out := r.Out()
	if r.Code != 0 || strings.Index(out, "e2e to stand down") > strings.Index(out, "lead to stand down") || !strings.Contains(out, "builder-1 to stand down") ||
		!strings.Contains(out, "its worktree now: 1 file is changed") || !strings.Contains(out, "3 agents to stand down") {
		t.Fatalf("dry, leaves first: exit %d:\n%s", r.Code, out)
	}
	if reqs, _ := filepath.Glob(filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "agents", "*", "standdown")); len(reqs) != 0 {
		t.Fatalf("a dry run asked: %v", reqs)
	}

	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	r = run("fleet", "stop", "--apply", "--wait", "20s")
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "2 stood down clean, 1 refused, 0 not running") ||
		!strings.Contains(r.Out(), "builder-1  left running: 1 file is changed (R3)") {
		t.Fatalf("apply: exit %d:\n%s", r.Code, r.Out())
	}
	c := calls(t, env)
	e2e, lead := strings.Index(c, "kill-session -t =tidy_e2e"), strings.Index(c, "kill-session -t =tidy_lead")
	if e2e < 0 || lead < e2e || strings.Contains(c, "kill-session -t =tidy_builder-1") {
		t.Errorf("the closes, e2e then lead, builder-1 left:\n%s", c)
	}
	log := enginetest.Ledger(t, env, "tidy")
	if n := strings.Count(log, `"standdown requested"`); n != 3 || strings.LastIndex(log, `"standdown requested"`) > strings.Index(log, `"closed"`) {
		t.Errorf("%d requests in the ledger, each before any close:\n%s", n, log)
	}
	if n := strings.Count(log, `"closed: stood down clean"`); n != 2 || !strings.Contains(log, `"refused stop: 1 file is changed"`) {
		t.Errorf("the closes in the ledger:\n%s", log)
	}

	_ = os.Remove(filepath.Join(agents, "builder-1", "wip.txt"))
	if r := run("fleet", "stop", "--apply", "--wait", "20s"); r.Code != 0 || !strings.Contains(r.Out(), "1 stood down clean, 0 refused, 2 not running") {
		t.Fatalf("again: exit %d:\n%s", r.Code, r.Out())
	}
}

// supersetFleetIn is a fleet machine whose project tidy runs its agent,
// builder, in the fake superset: the folder its skein.toml is in, its env,
// its runner, the fake's calls so far, and the agents' folder.
func supersetFleetIn(t *testing.T) (string, map[string]string, func(args ...string) clitest.Result, func() string, string) {
	t.Helper()
	dir, env, run := unkeptFleetMachine(t)
	fake := standin.Place(t, t.TempDir(), "superset")
	env["SKEIN_SUPERSET"], env["SKEIN_FAKE_SUPERSET_DIR"] = fake, t.TempDir()
	enginetest.Start(t, dir, env) // after the fake Superset, which its worker reads too
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "builder-1"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	if err := os.WriteFile(roster, []byte(strings.Replace(string(b), `launcher = "tmux"`, `launcher = "superset"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	ss := func() string {
		b, _ := os.ReadFile(filepath.Join(env["SKEIN_FAKE_SUPERSET_DIR"], "calls.log"))
		return string(b)
	}
	return dir, env, run, ss, agents
}

// The Superset launcher through the binary against the fake
// superset and the fake claude: up --apply makes one tagged workspace for
// the agent and runs skein's line in a terminal of it, status reads the
// session idle, plan is in step, open names the workspace, a dirty stop is
// refused and closes nothing, and a clean one closes the terminal and
// archives the workspace skein made, and no other. Then, under a fake
// whose terminals create opens no pane, as Superset 1.38's mostly doesn't,
// up, park and start, stop and up each show every live terminal
// by one tab.
//
// What it costs when this fails: launcher = "superset" starts nothing, as
// in the second live trial, or a stop leaves every workspace
// behind, or archives one with work in it; or a started or resumed agent
// runs where nobody can see it, as five starts in six did in e2e's live
// check.
func TestASupersetFleetStartsAndStops(t *testing.T) {
	t.Parallel()
	dir, env, run, ss, agents := supersetFleetIn(t)
	// A workspace a person made with skein's tag and name is never skein's.
	byHand := exec.CommandContext(t.Context(), env["SKEIN_SUPERSET"], "workspaces", "create", "--local", "--project", "p", "--name", "tidy-builder-1", "--tag", "skein:tidy", "--checkout", "local", "--json") //nolint:gosec // the test's own fake
	byHand.Env = append(testkit.Clean(os.Environ()), "SKEIN_FAKE_SUPERSET_DIR="+env["SKEIN_FAKE_SUPERSET_DIR"])
	if out, err := byHand.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if r := run("fleet", "start", "-n"); r.Code != 0 || !strings.Contains(r.Out(), "would start      builder-1") {
		t.Fatalf("plan: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "1 started") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	c := ss()
	if !strings.Contains(c, "workspaces create --local --project a0000000-0000-4000-8000-000000000002 --name tidy-builder-1 --tag skein:tidy --checkout local --json") ||
		!strings.Contains(c, "terminals create --local --workspace 00000000-0000-4000-8000-000000000002 --cwd") || !strings.Contains(c, "claude --session-id") {
		t.Fatalf("the launch:\n%s", c)
	}
	if strings.Contains(calls(t, env), "new-session") {
		t.Error("tmux was run for a superset project")
	}
	if r := run("fleet", "show"); r.Code != 0 || !strings.Contains(r.Stdout, "idle") {
		t.Fatalf("status: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start", "-n"); r.Code != 0 {
		t.Errorf("in step: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "attach", "builder-1"); r.Code != 0 || !strings.Contains(r.Out(), "superset workspaces open 00000000-0000-4000-8000-000000000002 --local") {
		t.Errorf("open: exit %d:\n%s", r.Code, r.Out())
	}

	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	wip := filepath.Join(agents, "builder-1", "wip.txt")
	_ = os.WriteFile(wip, []byte("x"), 0o600)
	if r := run("agent", "stop", "builder-1", "--apply", "--wait", "20s"); r.Code != ending.Code(ending.Refused) || strings.Contains(ss(), "terminals close") || strings.Contains(ss(), "panes close") || strings.Contains(ss(), "archive") {
		t.Fatalf("a dirty stop: exit %d:\n%s\n%s", r.Code, r.Out(), ss())
	}
	_ = os.Remove(wip)
	if r := run("agent", "stop", "builder-1", "--apply", "--wait", "20s"); r.Code != 0 || !strings.Contains(r.Out(), "stood down clean") {
		t.Fatalf("a clean stop: exit %d:\n%s", r.Code, r.Out())
	}
	c = ss()
	// the pane showing the terminal is closed with it
	if !strings.Contains(c, "panes close --workspace 00000000-0000-4000-8000-000000000002 --pane pane-") ||
		!strings.Contains(c, "workspaces archive 00000000-0000-4000-8000-000000000002 --local --json") ||
		strings.Contains(c, "archive 00000000-0000-4000-8000-000000000001") {
		t.Errorf("the close:\n%s", c)
	}
	// the dry run counts it as the start up --apply will make (#341)
	if r := run("fleet", "start", "-n"); r.Code != 0 || !strings.Contains(r.Out(), "1 to start") || !strings.Contains(r.Out(), "held down by skein agent stop") {
		t.Errorf("after the stop: exit %d:\n%s", r.Code, r.Out())
	}
	// Live on Superset 1.38: its terminals create mostly opens no
	// pane, so a start opens a tab for its terminal. From here the fake's
	// create opens none, and up, park and start, stop and up each leave
	// every live terminal of the agent's workspace shown by one tab, and no
	// tab showing a dead one. The runs from here take a copy of env: the
	// hooks above read it while they run.
	nopane := map[string]string{"SKEIN_FAKE_SUPERSET_NOPANE": "1"}
	for k, v := range env {
		nopane[k] = v
	}
	run = func(args ...string) clitest.Result {
		t.Helper()
		return clitest.RunIn(t, dir, nopane, args...)
	}
	// up releases it, into a new workspace: the old one is archived.
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "1 started") ||
		strings.Count(ss(), "workspaces create") != 3 { // the hand-made one, the first, the new one
		t.Errorf("up again: exit %d:\n%s\n%s", r.Code, r.Out(), ss())
	}
	shown(t, env, "fleet start")
	if r := run("agent", "pause", "builder-1", "--apply"); r.Code != 0 {
		t.Fatalf("park: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "start", "builder-1", "--apply"); r.Code != 0 {
		t.Fatalf("start after park: exit %d:\n%s", r.Code, r.Out())
	}
	shown(t, env, "park, then start")
	if r := run("agent", "stop", "builder-1", "--apply", "--wait", "20s"); r.Code != 0 {
		t.Fatalf("a clean stop, no pane: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "1 started") {
		t.Fatalf("up after the stop: exit %d:\n%s", r.Code, r.Out())
	}
	shown(t, env, "stop, then up")
}

// Through the binary: a project whose skein.toml sets [superset]
// workspaces = "session" starts its agent in a --session workspace, tagged
// with workspaces update, with no Superset project read and no checkout,
// its terminal in the agent's own folder; a clean stop archives it.
//
// What it costs when this fails: the setting is read and never reaches the
// launcher, so a fleet set to session keeps the clone workspaces whose git
// Superset's host polls (#644).
func TestASessionLayoutFleetStartsAndStops(t *testing.T) {
	t.Parallel()
	dir, env, run, ss, agents := supersetFleetIn(t)
	roster := filepath.Join(dir, "skein.toml")
	b, err := os.ReadFile(roster) //nolint:gosec // the test's own roster
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(roster, append(b, "\n[superset]\nworkspaces = \"session\"\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "1 started") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	c := ss()
	for _, want := range []string{
		"workspaces create --local --session --name tidy-builder-1 --json",
		"workspaces update 00000000-0000-4000-8000-000000000001 --local --tag skein:tidy --json",
		"terminals create --local --workspace 00000000-0000-4000-8000-000000000001 --cwd " + filepath.Join(agents, "builder-1"),
	} {
		if !strings.Contains(c, want) {
			t.Errorf("no %q in:\n%s", want, c)
		}
	}
	for _, never := range []string{"--project", "projects list", "--checkout"} {
		if strings.Contains(c, never) {
			t.Errorf("a session fleet ran %q:\n%s", never, c)
		}
	}
	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	if r := run("agent", "stop", "builder-1", "--apply", "--wait", "20s"); r.Code != 0 || !strings.Contains(r.Out(), "stood down clean") {
		t.Fatalf("a clean stop: exit %d:\n%s", r.Code, r.Out())
	}
	if !strings.Contains(ss(), "workspaces archive 00000000-0000-4000-8000-000000000001 --local --json") {
		t.Errorf("the session workspace was not archived:\n%s", ss())
	}
}

// shown fails t unless every live terminal of the agent's workspace is
// shown by one tab and no tab shows a dead one.
func shown(t *testing.T, env map[string]string, when string) {
	t.Helper()
	ws, _ := filepath.Glob(filepath.Join(env["SKEIN_FAKE_SUPERSET_DIR"], "ws", "*"))
	for _, w := range ws {
		live, _ := filepath.Glob(filepath.Join(w, "terms", "*"))
		ps, _ := filepath.Glob(filepath.Join(w, "panes", "*"))
		tabs := map[string]int{}
		for _, p := range ps {
			b, _ := os.ReadFile(p) //nolint:gosec // the fake's own file
			tabs[strings.TrimSpace(string(b))]++
		}
		for _, l := range live {
			if tabs[filepath.Base(l)] != 1 {
				t.Errorf("%s: terminal %s has %d tabs, want 1", when, filepath.Base(l), tabs[filepath.Base(l)])
			}
			delete(tabs, filepath.Base(l))
		}
		if len(tabs) != 0 {
			t.Errorf("%s: tabs show terminals that don't run: %v", when, tabs)
		}
		if len(live) > 0 {
			return
		}
	}
	t.Errorf("%s: no terminal runs", when)
}

// rosterOf is the roster file the registry holds for project, read through
// the Engine's socket: what a session skein starts carries as SKEIN_ROSTER.
func rosterOf(t *testing.T, env map[string]string, project string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	es, err := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein")).Projects(ctx)
	if err != nil {
		t.Fatalf("the registry through the Engine: %v", err)
	}
	for _, e := range es {
		if e.Name == project {
			return e.File
		}
	}
	t.Fatalf("%s is not in the registry", project)
	return ""
}
