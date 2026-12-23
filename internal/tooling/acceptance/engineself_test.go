package acceptance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// engineless is oneBuilder's tidy fleet with no Engine running and no
// Engine's unit loaded: the state folder short enough for the Engine's
// socket, the service manager's fake holding no unit. With beside, skein is
// clitest's, with skein-engine beside it as a release lays the two out and
// a page port of the Engine's own;
// without, a copy of skein alone in a folder, as go install leaves it.
func engineless(t *testing.T, beside bool) (map[string]string, func(args ...string) clitest.Result) {
	t.Helper()
	dir, env, run := unkeptFleetMachine(t)
	if !beside {
		bin := filepath.Join(isolate.TempDir(t), "skein")
		if err := os.Link(clitest.Binary(t), bin); err != nil {
			t.Fatalf("a skein alone: %v", err)
		}
		run = func(args ...string) clitest.Result {
			t.Helper()
			return clitest.RunAt(t, bin, dir, env, args...)
		}
	}
	env["XDG_STATE_HOME"], env["XDG_RUNTIME_DIR"] = testkit.ShortDir(t), testkit.ShortDir(t)
	env["SKEIN_FAKE_LAUNCHCTL_DIR"], env["SKEIN_FAKE_SYSTEMCTL_DIR"] = isolate.TempDir(t), isolate.TempDir(t)
	r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply")
	if r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	// init starts an Engine to register the fleet; the case starts with none
	for _, m := range startedEngine.FindAllStringSubmatch(r.Out(), -1) {
		pid, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatalf("the Engine's process %q: %v", m[1], err)
		}
		endEngine(t, standin.Note(pid))
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if beside {
		engineBesideSkein(t, env)
	}
	return env, run
}

// startedEngine is the process a command said it started the Engine as.
var startedEngine = regexp.MustCompile(`started skein-engine as process (\d+)`)

// stopsTheEngines ends, when t ends, every Engine out says a command
// started, by its pid (endEngine). None is
// left running on the machine that ran the test.
func stopsTheEngines(t *testing.T, out string) {
	t.Helper()
	for _, m := range startedEngine.FindAllStringSubmatch(out, -1) {
		pid, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatalf("the Engine's process %q: %v", m[1], err)
		}
		engine := standin.Note(pid) // now, while it is the one that was named
		t.Cleanup(func() { endEngine(t, engine) })
	}
}

// endEngine ends an Engine a command started, noted as it was named: a
// stop, which it takes as its signal to close its databases, and a kill past
// 10 s.
func endEngine(t *testing.T, engine standin.Noted) {
	t.Helper()
	end, err := engine.End(10 * time.Second)
	if errors.Is(err, standin.ErrStartUnread) || (err != nil && len(end.Alive) > 0) {
		t.Errorf("the Engine at %d was not ended: %v", engine.PID, err)
	}
}

// A first start on a machine where the Engine runs nowhere starts the
// Engine itself, skein-engine beside skein, and then the Engine's worker
// starts the agent, never the command's own round; it says the
// Engine does not start at login and how to turn that on; doctor says the same
// while it runs so; engine stop and engine start work on it with no unit.
//
// What it costs when this fails: a person's first start refuses, or runs
// its own round, on a machine whose Engine nobody has started yet; or an
// Engine a command started can't be stopped or started again by hand.
func TestAFirstStartStartsTheEngineThenTheAgent(t *testing.T) {
	t.Parallel()
	env, run := engineless(t, true)
	r := run("agent", "start", "builder", "--apply")
	stopsTheEngines(t, r.Out())
	if r.Code != 0 || startedEngine.FindString(r.Out()) == "" || !strings.Contains(r.Out(), "the Engine's worker applied it") {
		t.Fatalf("a first start: exit %d, want the Engine started, then builder started by its worker, not the command:\n%s", r.Code, r.Out())
	}
	for _, want := range []string{"start at login is off: skein engine enable turns it on", "skein engine stop stops it"} {
		if !strings.Contains(r.Out(), want) {
			t.Errorf("the start lacks %q:\n%s", want, r.Out())
		}
	}
	if c := calls(t, env); !strings.Contains(c, "new-session -d -s tidy_builder") {
		t.Errorf("no session was started:\n%s", c)
	}
	if d := run("doctor"); !strings.Contains(d.Out(), "skein-engine runs, started by a command, and start at login is off") {
		t.Errorf("doctor with the Engine a command started: exit %d:\n%s", d.Code, d.Out())
	}
	defer clitest.ClaudeHooks(t, env, "tidy")()
	if s := run("agent", "stop", "builder", "--apply", "--wait", "20s"); s.Code != 0 { // engine stop is refused while it runs
		t.Fatalf("stop builder: exit %d:\n%s", s.Code, s.Out())
	}
	if s := run("engine", "stop", "--apply"); s.Code != 0 || !strings.Contains(s.Out(), "the Engine is stopped until skein engine start") || strings.Contains(s.Out(), "next login") {
		t.Fatalf("engine stop with no unit: exit %d:\n%s", s.Code, s.Out())
	}
	s := run("engine", "start", "--apply")
	stopsTheEngines(t, s.Out())
	if s.Code != 0 || !strings.Contains(s.Out(), "the Engine is up") {
		t.Errorf("engine start with no unit: exit %d:\n%s", s.Code, s.Out())
	}
}

// With no skein-engine beside skein, as go install leaves it, a person's
// up, start, run and send each refuse (park's refusal is the same alone,
// TestAnEngineThatCantBeBroughtUpRefuses: no agent runs here to park), not ready, saying where the program
// was looked for, that a release carries both, and how to start the
// Engine; and none starts a session.
//
// What it costs when this fails: a command runs its own round with no
// Engine to take the fleet, or refuses without saying how to get one.
func TestWithNoSkeinEngineEachCommandRefusesAndSaysHowToGetIt(t *testing.T) {
	t.Parallel()
	env, run := engineless(t, false)
	env["SKEIN_SEND_WAIT"] = "0"
	var roots []string
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME"} {
		if env[k] != "" {
			roots = append(roots, env[k])
		}
	}
	none := func(string) bool { return false }
	before := snapshot(t, none, roots...)
	for _, line := range [][]string{
		{"agent", "start", "builder", "--apply"},
		{"fleet", "start", "--apply"},
		{"agent", "run", "reviewer", "read the diff", "--apply"},
		{"agent", "send", "builder", "the review is yours", "--apply"},
	} {
		r := run(line...)
		stopsTheEngines(t, r.Out())
		if r.Code != ending.Code(ending.NotReady) {
			t.Errorf("%s: exit %d, want not ready:\n%s", strings.Join(line, " "), r.Code, r.Out())
		}
		for _, want := range []string{"skein-engine is not at", "a release carries both", "Start it: skein engine start"} {
			if !strings.Contains(r.Out(), want) {
				t.Errorf("%s lacks %q:\n%s", strings.Join(line, " "), want, r.Out())
			}
		}
	}
	if c := calls(t, env); strings.Contains(c, "new-session") {
		t.Errorf("a command with no Engine started a session:\n%s", c)
	}
	// Nothing is written either: no session id is minted, no folder trusted
	// and no instance kept, where the Engine that would keep them is not up.
	after := snapshot(t, none, roots...)
	for p, was := range before {
		if after[p] != was {
			t.Errorf("a refused command changed %s", p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			t.Errorf("a refused command wrote %s", p)
		}
	}
}

// A first up on a machine where the Engine runs nowhere starts the Engine,
// skein-engine beside skein, and the Engine's worker starts the agents, the
// session id each launched kept in the fleet's database, where a resume
// reads it.
//
// What it costs when this fails: up refuses on a machine nobody has started
// the Engine on, or starts an agent whose session id is kept nowhere, so its
// next start drops the conversation.
func TestAFirstUpStartsTheEngineThenTheAgents(t *testing.T) {
	t.Parallel()
	env, run := engineless(t, true)
	r := run("fleet", "start", "--apply")
	stopsTheEngines(t, r.Out())
	if r.Code != 0 || startedEngine.FindString(r.Out()) == "" {
		t.Fatalf("a first up: exit %d, want the Engine started, then the agents:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); !strings.Contains(c, "new-session -d -s tidy_builder") {
		t.Errorf("no session was started:\n%s", c)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	l, ok, err := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein")).Launch(ctx, "tidy", "builder")
	if err != nil || !ok || l.Session == "" {
		t.Errorf("builder's launch row: %+v, kept %v, %v", l, ok, err)
	}
}
