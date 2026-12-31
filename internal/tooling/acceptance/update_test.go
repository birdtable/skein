//go:build cgo

package acceptance

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// hunted is whether this run is the flake-hunt workflow on a computer GitHub
// hosts, read before TestMain takes the run's variables away.
var hunted = os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted" && os.Getenv("GITHUB_WORKFLOW") == "flake-hunt" //nolint:gochecknoglobals // read once, before any test

// summary is the file a hosted job shows on its page, read before TestMain
// takes the run's variables away: a passed hunt prints no test's log.
var summary = os.Getenv("GITHUB_STEP_SUMMARY") //nolint:gochecknoglobals // read once, before any test

// A person on the release before replaces both programs with this tree's and
// restarts the Engine, with three agents running, one paused and a note held
// for a stopped one, goes back as our notes say, and updates again. What the fleet holds is read
// through the installed programs or off the files, never through this tree's
// client: the Engine of the release before speaks another door.
//
// What it costs when this fails: an update by our own notes starts an agent
// twice or loses it, drops a pause or a held note, refuses the tool calls of a
// session that was running, or reports a version fault that stays.
func TestAnUpdateFromTheReleaseBeforeKeepsTheFleet(t *testing.T) {
	t.Parallel()
	if !hunted {
		t.Skip("it fetches and builds the release before, so it runs only in the flake-hunt workflow") //nolint:forbidigo // tests.admission.5: needs the network and minutes of build
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Minute)
	defer cancel()

	release, old, next := bothReleases(ctx, t)
	installed := testkit.ShortDir(t)
	replace := func(from string) { replacePrograms(t, from, installed) }
	replace(old)

	dir, env := doorMachine(t)
	env[clitest.VarRun] = testkit.ShortDir(t)
	enginetest.MachineOfItsOwn(t, env)
	skein := filepath.Join(installed, "skein")
	person := func(args ...string) clitest.Result {
		t.Helper()
		r := clitest.RunAt(t, skein, dir, env, args...)
		t.Logf("skein %s: exit %d\n%s", strings.Join(args, " "), r.Code, r.Out())
		return r
	}
	must := func(args ...string) {
		t.Helper()
		if r := person(args...); r.Code != 0 {
			t.Fatalf("skein %s: exit %d", strings.Join(args, " "), r.Code)
		}
	}

	// under the release before
	writtenFleet(t, dir, "tidy", "me/tidy")
	roster := filepath.Join(dir, "skein.toml")
	b, err := os.ReadFile(roster)
	if err != nil {
		t.Fatal(err)
	}
	more := strings.Replace(string(b), "cap      = 1\n", "cap      = 5\n", 1)
	for _, n := range []string{"2", "3", "4", "5"} {
		more += `builder-` + n + ` = { kind = "builder", repo = "me/tidy" }` + "\n"
	}
	if err := os.WriteFile(roster, []byte(more), 0o600); err != nil {
		t.Fatal(err)
	}
	folder := func(agent string) string {
		return filepath.Join(env[clitest.VarData], "skein", "tidy", "agents", agent)
	}
	agents := []string{"builder-1", "builder-2", "builder-3", "builder-4", "builder-5"}
	for _, a := range agents {
		pushed(t, folder(a))
	}
	starts := func() map[string]int {
		all := calls(t, env)
		n := map[string]int{}
		for _, a := range agents {
			n[a] = strings.Count(all, "new-session -d -s tidy_"+a)
		}
		return n
	}
	must("engine", "start")
	must("fleet", "init")
	must("fleet", "start")
	for _, a := range agents {
		for starts()[a] == 0 {
			wait(ctx, t, "a start of "+a)
		}
		tookATurn(t, env, folder(a), hosted(t, env, "tidy", a))
	}
	must("agent", "pause", "builder-4")
	answered := clitest.ClaudeHooksAt(t, skein, env, "tidy")
	stopped := person("agent", "stop", "builder-5", "--wait", "30s")
	answered()
	if stopped.Code != 0 {
		t.Fatalf("skein agent stop builder-5: exit %d", stopped.Code)
	}
	const note = "held over the update: ticket 43"
	must("agent", "send", "builder-5", note)
	// held is whether the installed skein lists the note, whatever its words
	held := func() bool {
		t.Helper()
		r := person("agent", "send", "--held", "builder-5", "--dry-run")
		return r.Code == 0 && strings.Contains(r.Out(), note)
	}
	if !held() {
		t.Fatal("the note is not held")
	}
	session := hosted(t, env, "tidy", "builder-1")

	// shown is what a person reads of the fleet, and each agent's state in it
	shown := func() map[string]string {
		t.Helper()
		person("fleet", "show")
		r := person("fleet", "show", "--json")
		var read any
		if err := json.Unmarshal([]byte(r.Stdout), &read); err != nil {
			t.Fatalf("skein fleet show --json: exit %d: %v\n%s", r.Code, err, r.Out())
		}
		states := map[string]string{}
		statesIn(read, states)
		if len(states) < len(agents) {
			t.Fatalf("skein fleet show --json reads %d of %d agents:\n%s", len(states), len(agents), r.Stdout)
		}
		return states
	}
	call := func() clitest.Result {
		t.Helper()
		// as a session of 0.6 has them: the fleet by its name of today and the one before
		agent := map[string]string{"SKEIN_FLEET": "tidy", "SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "builder-1", "CLAUDE_PID": ""}
		maps.Copy(agent, env)
		tool := `{"session_id":"` + session + `","tool_name":"Bash","tool_input":{"command":"ls"}}`
		return clitest.RunAtStdin(t, skein, folder("builder-1"), agent, tool, "hook", "claude", "PreToolUse")
	}
	hook := func(when string) {
		t.Helper()
		r := call()
		if r.Code != 0 || strings.Contains(r.Out(), `"deny"`) {
			t.Errorf("%s, a tool call of the running session: exit %d, want it through:\n%s\nthe Engine said:\n%s", when, r.Code, r.Out(), enginetest.Output(env))
		}
		t.Logf("%s, the hook: exit %d\n%s", when, r.Code, r.Out())
	}
	before, was := starts(), shown()
	hook("under " + release)

	check := func(when string) {
		t.Helper()
		if r := person("engine", "restart"); r.Code != 0 {
			stopsTheEngines(t, r.Out())
			t.Fatalf("%s, skein engine restart: exit %d:\n%s", when, r.Code, enginetest.Output(env))
		} else {
			stopsTheEngines(t, r.Out())
		}
		// long enough for the new Engine's worker to make its first rounds
		for range 60 {
			wait(ctx, t, when)
		}
		hook(when)
		now := shown()
		for _, a := range agents {
			if n := starts()[a]; n != before[a] {
				t.Errorf("%s, %s was started %d times, %d before", when, a, n, before[a])
			}
			// a running agent's word moves with its hook events; a pause's and a stop's do not
			if running := a < "builder-4"; running && now[a] != "idle" && now[a] != "working" {
				t.Errorf("%s, %s reads %q, want it up", when, a, now[a])
			} else if !running && now[a] != was[a] {
				t.Errorf("%s, %s reads %q, %q before", when, a, now[a], was[a])
			}
		}
		if !held() {
			t.Errorf("%s, the held note is gone", when)
		}
		for _, args := range [][]string{{"fleet", "show"}, {"agent"}, {"doctor"}} {
			if said := person(args...).Out(); strings.Contains(said, reasons.RestartEngine()) {
				t.Errorf("%s, skein %s reports a version fault:\n%s", when, args[0], said)
			}
		}
	}
	between := func(when string) {
		t.Helper()
		read := "## " + when + "\n"
		for _, args := range [][]string{{"version"}, {"fleet", "show"}, {"agent"}, {"doctor"}} {
			read += "\n`skein " + strings.Join(args, " ") + "`\n\n```\n" + person(args...).Out() + "\n```\n"
		}
		show(t, read)
		refusedDown(t, when, call())
	}

	replaced(ctx, t, env, func() { replace(next) })
	between("this tree's programs, the Engine not yet restarted")
	check("after the update")
	must("engine", "stop", "--back-to", release)
	replace(old)
	between(release + " put back, the Engine not yet restarted")
	check("after going back")
	replaced(ctx, t, env, func() { replace(next) })
	between("this tree's programs again, the Engine not yet restarted")
	check("after the update again")
}

// sessionGiven is the session id on a claude command line.
var sessionGiven = regexp.MustCompile(`--session-id[\s=]+([0-9a-f-]{36})`)

// hosted is the session id agent's start launched, off the command line the
// fake tmux keeps for the session it hosts.
func hosted(t *testing.T, env map[string]string, project, agent string) string {
	t.Helper()
	argv, err := os.ReadFile(filepath.Join(env["SKEIN_FAKE_TMUX_DIR"], "sessions", project+"_"+agent, "argv"))
	if err != nil {
		t.Fatal(err)
	}
	id := sessionGiven.FindSubmatch(argv)
	if id == nil {
		t.Fatalf("%s's command line names no session:\n%s", agent, argv)
	}
	return string(id[1])
}

// refusedDown holds r, a tool call made with no Engine, to being refused as
// engine_down.
func refusedDown(t *testing.T, when string, r clitest.Result) {
	t.Helper()
	if !strings.Contains(r.Out(), `"deny"`) || !strings.Contains(r.Out(), string(reasons.CauseEngineDown)) {
		t.Errorf("%s, a tool call of the running session: exit %d, want it refused as %s:\n%s", when, r.Code, reasons.CauseEngineDown, r.Out())
	}
	t.Logf("%s, the hook: exit %d\n%s", when, r.Code, r.Out())
}

// replaced replaces the programs and waits for the running Engine to end on
// that, as it does 2 s after. It leaves the next start to the login unit,
// and this machine has none.
func replaced(ctx context.Context, t *testing.T, env map[string]string, replace func()) {
	t.Helper()
	at := time.Now()
	replace()
	for range 120 { // a minute of waits
		stop, down := enginetest.Ended(ctx, t, env)
		if down && stop.At.After(at) {
			if stop.Reason != spec.EngineStopReplaced {
				t.Fatalf("the Engine stopped for %q, want %q:\n%s", stop.Reason, spec.EngineStopReplaced, enginetest.Output(env))
			}
			return
		}
		wait(ctx, t, "the Engine to end on its replaced program")
	}
	t.Fatalf("the Engine did not end on its replaced program:\n%s", enginetest.Output(env))
}

// show adds text to the job's page, where there is one.
func show(t *testing.T, text string) {
	t.Helper()
	if summary == "" {
		return
	}
	f, err := os.OpenFile(summary, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(text + "\n")
	if err := errors.Join(err, f.Close()); err != nil {
		t.Fatal(err)
	}
}

// bothReleases is the release a person updates from, the latest the module
// proxy serves, with a folder of its programs, and one of this tree's,
// stamped as the patch after it.
func bothReleases(ctx context.Context, t *testing.T) (release, old, next string) {
	t.Helper()
	old = testkit.ShortDir(t)
	proxied := func(args ...string) string {
		t.Helper()
		c := exec.CommandContext(ctx, "go", args...) //nolint:gosec // this test's own words and the proxy's version
		c.Dir = old                                  // outside this tree's module
		c.Env = append(testkit.Clean(os.Environ()), "GOBIN="+old, "GOPROXY=https://proxy.golang.org", "GOSUMDB=sum.golang.org", "GONOPROXY=", "GOFLAGS=")
		out, err := c.Output()
		if err != nil {
			if said, ok := errors.AsType[*exec.ExitError](err); ok {
				out = said.Stderr
			}
			t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	release = proxied("list", "-m", "-f", "{{.Version}}", "github.com/birdtable/skein@latest")
	proxied("install", "github.com/birdtable/skein/cmd/...@"+release)
	stem, patch, _ := strings.CutLast(release, ".")
	n, err := strconv.Atoi(patch)
	if err != nil {
		t.Fatalf("the latest release is %q, not vX.Y.Z", release)
	}
	stamp := stem + "." + strconv.Itoa(n+1)
	next = testkit.ShortDir(t)
	skeinProgram.X("main.version", stamp).Install(t, next, "skein")
	enginetest.Program.X("main.version", stamp).Install(t, next, "skein-engine")
	testkit.Build("cmd/skein-hook").Install(t, next, "skein-hook")
	testkit.Build("cmd/skein-database").X("main.version", stamp).Install(t, next, "skein-database")
	return release, old, next
}

// replacePrograms puts from's programs where a person has them installed, and
// takes away the one a release before v0.8 has none of.
func replacePrograms(t *testing.T, from, installed string) {
	t.Helper()
	for _, name := range []string{"skein", "skein-engine", "skein-hook", "skein-database"} {
		to := filepath.Join(installed, name)
		if err := os.Remove(to); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(from, name))
		if os.IsNotExist(err) && name == "skein-database" {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(filepath.Join(from, name))
		if err != nil {
			t.Fatal(err)
		}
		isolate.WriteProgram(t, to, b, fi.Mode())
	}
}

// statesIn puts into states the state of every agent's object in v, by name.
func statesIn(v any, states map[string]string) {
	switch x := v.(type) {
	case map[string]any:
		name, _ := x["name"].(string)
		if state, ok := x["state"].(string); ok && name != "" {
			states[name] = state
		}
		for _, in := range x {
			statesIn(in, states)
		}
	case []any:
		for _, in := range x {
			statesIn(in, states)
		}
	}
}

// wait is one short step of a wait that ctx bounds.
func wait(ctx context.Context, t *testing.T, what string) {
	t.Helper()
	select {
	case <-ctx.Done():
		t.Fatalf("out of time waiting for %s:\n%s", what, ctx.Err())
	case <-time.After(500 * time.Millisecond):
	}
}
