// Package acceptance runs the real binary, the way a script or a person at a
// pipe runs it: its exit codes, what it prints where, and what a dry run
// writes, which is nothing (R1). The unit tests call each command's function;
// this is the process around them, main and Execute included.
package acceptance

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// acme is the fixture roster, by its absolute path, since each run is in a
// folder of its own.
func acme(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "formation", "testdata", "acme.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Each command's exit code, after sysexits (D15), and the words a script or a
// person reads first. plan reads the ledger, so its case has an Engine.
//
// What it costs when this fails: a refusal exits 0 and a script carries on, a
// typo runs something, or help fails before anything is set up.
func TestEachCommandExitsWithItsCode(t *testing.T) {
	t.Parallel()
	cases := []struct {
		args []string
		code int
		says string
	}{
		{nil, 0, "A project writes its agents down once"},
		{[]string{"--help"}, 0, "start <name>"},
		{[]string{"fleet", "show", "--help"}, 0, "skein agent"},
		{[]string{"fleet", "check", "--file", acme(t)}, 0, "ok  3 agents, 2 teams, 2 kinds, depth 3"},
		{[]string{"fleet", "check"}, ending.Code(ending.Failed), "skein.toml"},
		{[]string{"agent", "start", "builder"}, ending.Code(ending.NotReady), "skein.toml"},
		{[]string{"fleet", "start", "--apply"}, ending.Code(ending.NotReady), "skein.toml"},
		{[]string{"agent", "start", "builder", "--file", acme(t)}, ending.Code(ending.Usage), "acme declares no agent called builder"},
		{[]string{"fleet", "start", "--watch", "--file", acme(t)}, ending.Code(ending.Usage), "--watch applies each round"},
		{[]string{"job"}, 0, "machine.toml has no [jobs]"},
		{[]string{"hook", "list"}, 1, "skein hook list is not built"},
		{[]string{"fleet", "usage"}, ending.Code(ending.NotReady), "skein.toml"},
		{[]string{"fleet", "usage", "--resources"}, 1, "skein fleet usage --resources is not built"},
		{[]string{"doctor", "--capacity", "mini", "--file", acme(t)}, ending.Code(ending.NotReady), "no machine.toml, so no profile to plan for"},
		{[]string{"fleet", "show", "--json", "--file", acme(t)}, 0, `"schema": 1`},
		{[]string{"sapwn"}, ending.Code(ending.Usage), `unknown command "sapwn"`},
		{[]string{"sta"}, ending.Code(ending.Usage), "Did you mean start or status or stop?"},
		{[]string{"stauts"}, ending.Code(ending.Usage), " status?"},
		{[]string{"roster"}, ending.Code(ending.Usage), "Did you mean check?"},
		{[]string{"agent", "start"}, ending.Code(ending.Usage), "accepts 1 arg"},
		{[]string{"fleet", "show", "--nope"}, ending.Code(ending.Usage), "unknown flag: --nope"},
		{[]string{"version"}, 0, "skein  v"}, // v0.0.0-<commit> untagged, the tag on a release
	}
	check := func(env map[string]string, args []string, code int, says string) {
		r := clitest.Run(t, env, args...)
		if r.Code != code || !strings.Contains(r.Out(), says) {
			t.Errorf("skein %s: exit %d, want %d and %q:\n%s", strings.Join(args, " "), r.Code, code, says, r.Out())
		}
	}
	for _, c := range cases {
		check(nil, c.args, c.code, c.says)
	}
	env := map[string]string{}
	enginetest.Start(t, isolate.TempDir(t), env)
	// superset holds nothing it never started
	check(env, []string{"fleet", "start", "-n", "--file", acme(t)}, ending.Code(ending.Failed), "plan acme: 0 to start, 3 queued")
}

// Off a terminal nothing is painted, and what a program reads is only what it
// asked for: --json is JSON from its first byte, and the hook prints nothing.
//
// What it costs when this fails: a log fills with escapes, the banner's
// heading lands in front of JSON a script parses, or Claude reads a heading
// as the brief.
func TestWhatAProgramReadsIsOnlyWhatItAskedFor(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"version", "--json"}, {"fleet", "show", "--json", "--file", acme(t)}} {
		r := clitest.Run(t, nil, args...)
		var v map[string]any
		if r.Code != 0 || json.Unmarshal([]byte(r.Stdout), &v) != nil || v["schema"] != float64(1) {
			t.Errorf("skein %s: exit %d, not a schema 1 report:\n%s", strings.Join(args, " "), r.Code, r.Out())
		}
	}
	r := clitest.Run(t, nil, "hook", "claude", "SessionStart")
	if r.Code != 0 || r.Out() != "" {
		t.Errorf("the hook: exit %d:\n%s", r.Code, r.Out())
	}
	r = clitest.Run(t, map[string]string{"NO_COLOR": "", "CI": "1"}, "fleet", "show", "--file", acme(t))
	if strings.Contains(r.Out(), "\x1b[") || r.Code != 0 {
		t.Errorf("status in CI: exit %d, painted:\n%q", r.Code, r.Out())
	}
}

// init writes nothing until --apply, then a roster its own check passes, and
// never over one that is there (R1).
//
// What it costs when this fails: a dry run writes a project's files, or a
// second init loses the roster somebody wrote.
func TestInitWritesOnlyWithApply(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "tidy")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	r := clitest.RunIn(t, dir, nil, "fleet", "init")
	if _, err := os.Stat(filepath.Join(dir, "skein.toml")); r.Code != 0 || err == nil || !strings.Contains(r.Out(), "skein fleet init --apply") {
		t.Fatalf("the dry run: exit %d, wrote %v:\n%s", r.Code, err == nil, r.Out())
	}
	if r = clitest.RunIn(t, dir, nil, "fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("init --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if r = clitest.RunIn(t, dir, nil, "fleet", "check"); r.Code != 0 || !strings.Contains(r.Out(), "ok  1 agent") {
		t.Errorf("check over what init wrote: exit %d:\n%s", r.Code, r.Out())
	}
	before, _ := os.ReadFile(filepath.Join(dir, "skein.toml"))
	r = clitest.RunIn(t, dir, nil, "fleet", "init", "--apply", "--name", "other")
	after, _ := os.ReadFile(filepath.Join(dir, "skein.toml"))
	if r.Code != 1 || string(before) != string(after) || !strings.Contains(r.Out(), "is there already") {
		t.Errorf("a second init: exit %d, changed %v:\n%s", r.Code, string(before) != string(after), r.Out())
	}
}

// SessionStart's stdout is the brief, through the real binary: who the agent
// is and the summary its roster gives it, for a session skein started. Its
// binding rides the start's event to the Engine, no file in the state
// folder, and nothing else is printed. Its
// watchPaths are the inbox and the stand-down request (D7).
//
// What it costs when this fails: Claude adds a banner or a log line to the
// agent's context, or an agent is never told what it is responsible for.
func TestSessionStartBriefsTheAgent(t *testing.T) {
	t.Parallel()
	engine := map[string]string{}
	enginetest.Start(t, isolate.TempDir(t), engine)
	enginetest.Register(t, engine, "acme", acme(t))
	env := map[string]string{"XDG_STATE_HOME": engine["XDG_STATE_HOME"], "XDG_RUNTIME_DIR": engine["XDG_RUNTIME_DIR"], "XDG_DATA_HOME": t.TempDir(), "XDG_CONFIG_HOME": engine["XDG_CONFIG_HOME"],
		"SKEIN_PROJECT": "acme", "SKEIN_AGENT": "hub", "SKEIN_ROSTER": acme(t), "CLAUDE_PID": "", "SKEIN_CONFIG": "3f2a9c1d0e4b"}
	r := clitest.RunStdin(t, t.TempDir(), env, `{"session_id":"0f1e2d3c-4b5a-4968-8776-655443322110","source":"compact"}`, "hook", "claude", "SessionStart")
	var out struct {
		H struct {
			Event   string   `json:"hookEventName"`
			Context string   `json:"additionalContext"`
			Watch   []string `json:"watchPaths"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(r.Stdout), &out); r.Code != 0 || r.Stderr != "" || err != nil || out.H.Event != "SessionStart" ||
		!strings.Contains(out.H.Context, "you are          hub, orchestrator on core") ||
		!strings.Contains(out.H.Context, "responsible for  Delivery: tickets in") || len(out.H.Watch) != 2 ||
		!strings.HasSuffix(out.H.Watch[0], "/wake") || !strings.HasSuffix(out.H.Watch[1], "standdown") {
		t.Errorf("exit %d (%v):\nstdout %q\nstderr %q", r.Code, err, r.Stdout, r.Stderr)
	}
	if strings.Count(r.Stdout, "\n") != 1 {
		t.Errorf("SessionStart printed more than its one JSON line: %q", r.Stdout)
	}
	if _, err := os.Stat(filepath.Join(env["XDG_STATE_HOME"], "skein", "acme", "agents", "hub", "session.json")); err == nil {
		t.Error("the start wrote a binding file, which nothing reads")
	}
}

// The closed guards through the real binary: a push in a phase skein can't
// read is denied as JSON on stdout with exit 0, a question in it too, and
// a command that is no push prints nothing (R9). Nothing is
// fetched: the phase's clone is not there.
//
// What it costs when this fails: Claude reads a banner as the hook's
// output, or a broken phase lets a push through.
func TestTheClosedGuardsDenyThroughTheBinary(t *testing.T) {
	t.Parallel()
	engine := map[string]string{}
	enginetest.Start(t, isolate.TempDir(t), engine)
	state, fleet := engine["XDG_STATE_HOME"], t.TempDir()
	roster := "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n[phase]\nrepo = \"acme/hq\"\nfile = \"phase.json\"\n" +
		"[states.night]\nunattended = true\nask = [\"hub\"]\n[rules.irreversible]\ntags = [\"bash:git push *\"]\n" +
		"[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\nbuilder-2 = { kind = \"builder\", repo = \"acme/shop\", reports_to = \"hub\" }\n"
	if err := os.WriteFile(filepath.Join(fleet, "skein.toml"), []byte(roster), 0o600); err != nil {
		t.Fatal(err)
	}
	enginetest.Register(t, engine, "acme", filepath.Join(fleet, "skein.toml"))
	env := map[string]string{"XDG_STATE_HOME": state, "XDG_DATA_HOME": t.TempDir(), "XDG_CONFIG_HOME": engine["XDG_CONFIG_HOME"],
		"XDG_RUNTIME_DIR": engine["XDG_RUNTIME_DIR"], "SKEIN_PROJECT": "acme", "SKEIN_AGENT": "builder-2"}
	// acme's database is opened here, by a first row, so a guard's row has not
	// that to wait for; the report reads the refusals from the Engine
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	opened := event.Event{TS: time.Now(), Project: "acme", Agent: "hub", Kind: spec.SpoolNotified, Src: "reconcile", V: event.Version}
	opened.ID = event.NewID(opened.TS)
	if err := engineclient.AtSocket(filepath.Join(state, "skein")).PutEvent(ctx, opened, nil); err != nil {
		t.Fatalf("a first row: %v", err)
	}
	push := `{"tool_name":"Bash","cwd":"/nowhere","tool_input":{"command":"git push origin main"}}`
	r := clitest.RunStdin(t, t.TempDir(), env, push, "hook", "claude", "PreToolUse", "gate")
	if r.Code != 0 || !strings.Contains(r.Stdout, `"permissionDecision":"deny"`) || !strings.Contains(r.Stdout, "the phase could not be read") || strings.Count(r.Stdout, "\n") != 1 {
		t.Errorf("push: exit %d\nstdout %q\nstderr %q", r.Code, r.Stdout, r.Stderr)
	}
	r = clitest.RunStdin(t, t.TempDir(), env, `{"tool_name":"Bash","tool_input":{"command":"git status"}}`, "hook", "claude", "PreToolUse", "gate")
	if r.Code != 0 || r.Stdout != "" {
		t.Errorf("git status: exit %d %q", r.Code, r.Stdout)
	}
	r = clitest.RunStdin(t, t.TempDir(), env, `{"tool_name":"AskUserQuestion","tool_input":{"questions":[]}}`, "hook", "claude", "PreToolUse", "ask")
	if r.Code != 0 || !strings.Contains(r.Stdout, "unattended run: send your question up the ladder") {
		t.Errorf("ask: exit %d %q %q", r.Code, r.Stdout, r.Stderr)
	}
	r = clitest.RunIn(t, fleet, env, "fleet", "report", "--since", "2h")
	if r.Code != 0 || !strings.Contains(r.Out(), "## Needs you") || !strings.Contains(r.Out(), "guard refusals") && !strings.Contains(r.Out(), "## Guard refusals") {
		t.Errorf("report: exit %d\n%s", r.Code, r.Out())
	}
	if !strings.Contains(r.Out(), "gate, builder-2: 1 refusal") || !strings.Contains(r.Out(), "ask, builder-2: 1 refusal") {
		t.Errorf("the report does not list the two refusals the guards just made:\n%s", r.Out())
	}
}

// A session that was never handed its roster's path, one started before the
// registry moved into the database, is briefed with the roster unread, naming
// the missing SKEIN_ROSTER and saying to start the agent again (R5). Its
// pushes are not held for this: the Engine answers the gate from the registry.
//
// What it costs when this fails: every agent started before a release begins
// with no brief and no word of why, and has nothing to act on.
func TestASessionWithoutItsRosterIsBriefedThatItIsUnread(t *testing.T) {
	t.Parallel()
	engine := map[string]string{}
	enginetest.Start(t, isolate.TempDir(t), engine)
	enginetest.Register(t, engine, "acme", acme(t))
	env := map[string]string{"XDG_STATE_HOME": engine["XDG_STATE_HOME"], "XDG_DATA_HOME": isolate.TempDir(t), "XDG_CONFIG_HOME": engine["XDG_CONFIG_HOME"],
		"XDG_RUNTIME_DIR": engine["XDG_RUNTIME_DIR"], "SKEIN_PROJECT": "acme", "SKEIN_AGENT": "builder-2", "SKEIN_ROSTER": ""}
	r := clitest.RunStdin(t, isolate.TempDir(t), env, `{"session_id":"0f1e2d3c-4b5a-4968-8776-655443322110","source":"compact"}`, "hook", "claude", "SessionStart")
	if r.Code != 0 || !strings.Contains(r.Stdout, "roster          the roster is unread") || !strings.Contains(r.Stdout, "SKEIN_ROSTER") || !strings.Contains(r.Stdout, "start the agent again") {
		t.Errorf("exit %d\nstdout %q\nstderr %q", r.Code, r.Stdout, r.Stderr)
	}
}
