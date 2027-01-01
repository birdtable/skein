//go:build cgo && update

package acceptance

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	filewrite "github.com/birdtable/go-files/write"
	gp "github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/names"
	skeinprograms "github.com/birdtable/skein/internal/kernel/programs"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// summary is the file a hosted job shows on its page, read before TestMain
// takes the run's variables away: a passed run prints no test's log.
var summary = os.Getenv("GITHUB_STEP_SUMMARY") //nolint:gochecknoglobals // read once, before any test

// A person on the release before replaces its programs in place with this
// tree's and restarts the Engine, with three agents running, one paused and a
// note held for a stopped one. The first try fails, its skein-database half a
// file, so the programs kept beside the new ones go back. Then the update, one
// more to the release after it while skein-database runs, that one in an app
// with links in the programs' places, as a Mac's archive is, back as our notes
// say, and the update again. Each tool call is the command the session was
// launched with, never one of a later release. Last, an agent started after the
// update, whose hooks run skein-hook, lives through the way back too. What the fleet holds is read
// through the installed programs or off the files, never through this tree's
// client: the Engine of the release before speaks another door.
//
// It fetches and builds the release before, so it is built with the tag update
// alone: ci-update runs it, on each system, in every drain.
//
// Run elevated, as a hosted Windows runner runs everything, every command of
// skein refuses (R6), so it holds there what needs none: replacedAlone.
//
// What it costs when this fails: an update by our own notes starts an agent
// twice or loses it, drops a pause or a held note, refuses the tool calls of a
// session that was running, or reports a version fault that stays.
func TestAnUpdateFromTheReleaseBeforeKeepsTheFleet(t *testing.T) {
	t.Parallel()
	if proc.Elevated() {
		replacedAlone(t)
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 9*time.Minute) // under the 10 the check has
	defer cancel()

	release, old, next, later := releases(ctx, t)
	installed := &programs{dir: testkit.ShortDir(t)}
	installed.put(t, old.dir)

	dir, env := doorMachine(t)
	env[clitest.VarRun] = testkit.ShortDir(t)
	enginetest.MachineOfItsOwn(t, env)
	skein := installed.at("skein")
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
	agents := []string{"builder-1", "builder-2", "builder-3", "builder-4", "builder-5"}
	fleetOf(t, dir, agents)
	folder := func(agent string) string {
		return filepath.Join(env[clitest.VarData], "skein", "tidy", "agents", agent)
	}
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
	gate := bashHook(t, env, "tidy", "builder-1")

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
	as := func(agent, session string, gate hookCommand) clitest.Result {
		t.Helper()
		// as a session of 0.6 has them: the fleet by its name of today and the one before
		vars := map[string]string{"SKEIN_FLEET": "tidy", "SKEIN_PROJECT": "tidy", "SKEIN_AGENT": agent, "CLAUDE_PID": ""}
		maps.Copy(vars, env)
		tool := `{"session_id":"` + session + `","tool_name":"Bash","tool_input":{"command":"ls"}}`
		return clitest.RunAtStdin(t, gate.Command, folder(agent), vars, tool, gate.Args...)
	}
	call := func() clitest.Result { t.Helper(); return as("builder-1", session, gate) }
	through := func(when string, r clitest.Result) {
		t.Helper()
		if r.Code != 0 || strings.Contains(r.Out(), `"deny"`) {
			t.Errorf("%s, a tool call of the running session: exit %d, want it through:\n%s\nthe Engine said:\n%s", when, r.Code, r.Out(), enginetest.Output(env))
		}
		t.Logf("%s, the hook: exit %d\n%s", when, r.Code, r.Out())
	}
	hook := func(when string) { t.Helper(); through(when, call()) }
	before, was := starts(), shown()
	hook("under " + release)

	check := func(when, verb string) {
		t.Helper()
		r := person("engine", verb)
		stopsTheEngines(t, r.Out())
		if r.Code != 0 {
			t.Fatalf("%s, skein engine %s: exit %d:\n%s", when, verb, r.Code, enginetest.Output(env))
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

	// databaseRuns is the process of the skein-database that answers, which is of's
	databaseRuns := func(when string, of built) int {
		t.Helper()
		pid, build := enginetest.DatabaseUp(ctx, t, installed.at("skein-database"), dir, env)
		if !strings.Contains(build, of.version) {
			t.Errorf("%s, the skein-database that answers is %q, want %s", when, build, of.version)
		}
		return pid
	}

	replaced(ctx, t, env, func() { installed.put(t, halfDatabase(t, next.dir)) })
	if r := person("engine", "restart"); r.Code == 0 {
		stopsTheEngines(t, r.Out())
		t.Fatalf("skein engine restart went through with half a skein-database:\n%s", r.Out())
	}
	refusedDown(t, "after an update that failed", call())
	installed.putBack(t)
	check(release+" put back after an update that failed", "start")

	replaced(ctx, t, env, func() { installed.put(t, next.dir) })
	between("this tree's programs, the Engine not yet restarted")
	check("after the update", "restart")

	ran := databaseRuns("after the update", next)
	replaced(ctx, t, env, func() { installed.putApp(t, later.dir) })
	between("the release after it, in an app where the system has them, the Engine not yet restarted")
	check("after an update while skein-database ran", "restart")
	if now := databaseRuns("after an update while skein-database ran", later); now == ran {
		t.Errorf("the skein-database of before the update still answers, process %d", now)
	}

	must("engine", "stop", "--back-to", release)
	installed.put(t, old.dir)
	between(release + " put back, the Engine not yet restarted")
	check("after going back", "restart")
	replaced(ctx, t, env, func() { installed.put(t, next.dir) })
	between("this tree's programs again, the Engine not yet restarted")
	check("after the update again", "restart")

	// a session started after the update, which runs skein-hook
	must("agent", "start", "builder-5")
	for starts()["builder-5"] == before["builder-5"] {
		wait(ctx, t, "a start of builder-5 after the update")
	}
	newer, small := hosted(t, env, "tidy", "builder-5"), bashHook(t, env, "tidy", "builder-5")
	// a start writes the program's path with its links followed, as /tmp is one on a Mac
	if want, err := filepath.EvalSymlinks(installed.at("skein-hook")); err != nil || small.Command != want {
		t.Errorf("a session started after the update runs %s before a Bash call, want %s (%v)", small.Command, want, err)
	}
	through("a session started after the update", as("builder-5", newer, small))
	must("engine", "stop", "--back-to", release)
	installed.put(t, leavesHook(t, old.dir, next.dir))
	refusedDown(t, release+" put back under a session started after the update", as("builder-5", newer, small))
	must("engine", "restart")
	through(release+" run under a session started after the update", as("builder-5", newer, small))
	hook(release + " run again")
}

// leavesHook is a copy of from's programs with newer's skein-hook among them:
// the archives before v0.8.2 hold none, so unpacking one leaves the newer there.
func leavesHook(t *testing.T, from, newer string) string {
	t.Helper()
	dir := isolate.TempDir(t)
	if err := os.CopyFS(dir, os.DirFS(from)); err != nil {
		t.Fatal(err)
	}
	name := gp.LocalFileName("skein-hook")
	b, err := os.ReadFile(filepath.Join(newer, name))
	if err := errors.Join(err, os.Remove(filepath.Join(dir, name))); err != nil { // the module proxy's build has one
		t.Fatal(err)
	}
	isolate.Program(t, filepath.Join(dir, name), b)
	return dir
}

// replacedAlone is the update with no command of skein's: the programs are
// replaced in place while skein-database runs, which serves on as it was, and
// the one that answers after it is ended and stepped the databases, as an
// Engine's restart has it do, is the new one.
//
// It goes on outside the runner's job, as a person's terminal is: that job
// lets no program leave it, and skein-database outlives what starts it.
func replacedAlone(t *testing.T) {
	t.Helper()
	show(t, "This run is elevated, and skein never runs as root (R6): the programs were replaced while skein-database ran, and no fleet was updated, nor a session's tool call answered, nor a way back taken.")
	if !testkit.OutsideJobs(t) {
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 9*time.Minute) // under the 10 the check has
	defer cancel()
	_, old, next, later := releases(ctx, t)
	installed := &programs{dir: isolate.TempDir(t)} // no socket is in it, and a second process has no short folder
	installed.put(t, old.dir)
	d, err := dirs.ReadHere(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	// an updated machine ran skein before, so its state folder is there
	if err := os.MkdirAll(d.State, os.FileMode(0o700)); err != nil {
		t.Fatal(err)
	}
	s := databaseclient.Starter{State: d.State, End: proc.EndDatabase, Start: func() (spec.EngineStarted, error) {
		return proc.StartDatabase(installed.at("skein-database"), filepath.Join(d.State, names.Engine, spec.DatabasePanicFile), nil)
	}}
	t.Cleanup(func() {
		if _, err := databaseclient.Stop(context.WithoutCancel(ctx), d.State, proc.EndDatabase); err != nil {
			t.Errorf("the case's skein-database: %v", err)
		}
	})
	// answers is the process of the skein-database that answers, started where
	// none runs, which is of's and has the machine's database open
	answers := func(when string, of built) int {
		t.Helper()
		p, err := s.Up(ctx)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		defer p.Close()
		if err := p.Open(ctx, spec.MachineDatabaseName); err != nil {
			t.Errorf("%s, the machine's database does not open: %v", when, err)
		}
		h, err := p.Health(ctx)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if !strings.Contains(h.Build, of.version) {
			t.Errorf("%s, the skein-database that answers is %q, want %s", when, h.Build, of.version)
		}
		return h.PID
	}

	installed.put(t, next.dir)
	ran := answers("after the update", next)
	installed.put(t, later.dir)
	if now := answers("replaced while it ran", next); now != ran {
		t.Errorf("replaced while it ran, skein-database is process %d, %d before", now, ran)
	}
	broken, err := s.Step(ctx, []string{spec.MachineDatabaseName}, "", proc.StopDatabase)
	if err != nil || len(broken) > 0 {
		t.Fatalf("the new skein-database's step: %v, %v", broken, err)
	}
	if now := answers("after the restart", later); now == ran {
		t.Errorf("the skein-database of before the update still answers, process %d", now)
	}
}

// fleetOf writes the fleet tidy into dir, with room for agents, all builders.
func fleetOf(t *testing.T, dir string, agents []string) {
	t.Helper()
	writtenFleet(t, dir, "tidy", "me/tidy")
	roster := filepath.Join(dir, "skein.toml")
	b, err := os.ReadFile(roster)
	if err != nil {
		t.Fatal(err)
	}
	more := strings.Replace(string(b), "cap      = 1\n", "cap      = "+strconv.Itoa(len(agents))+"\n", 1)
	for _, a := range agents[1:] { // writtenFleet's own is the first
		more += a + ` = { kind = "builder", repo = "me/tidy" }` + "\n"
	}
	if err := os.WriteFile(roster, []byte(more), 0o600); err != nil {
		t.Fatal(err)
	}
}

// sessionGiven is the session id on a claude command line, a new session's or
// the one it resumes.
var sessionGiven = regexp.MustCompile(`--(?:session-id|resume)[\s=]+([0-9a-f-]{36})`)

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

// pluginGiven is the first plugin folder on a claude command line, skein's.
var pluginGiven = regexp.MustCompile(`--plugin-dir[\s=]+(\S+)`)

// A hookCommand is one command of a plugin's hooks.json, as Claude runs it.
type hookCommand struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// bashHook is the command agent's session runs before a Bash call, out of the
// plugin its start launched it with. The session keeps it for as long as it
// lives, whatever the file says after a later start.
func bashHook(t *testing.T, env map[string]string, project, agent string) hookCommand {
	t.Helper()
	argv, err := os.ReadFile(filepath.Join(env["SKEIN_FAKE_TMUX_DIR"], "sessions", project+"_"+agent, "argv"))
	if err != nil {
		t.Fatal(err)
	}
	dir := pluginGiven.FindSubmatch(argv)
	if dir == nil {
		t.Fatalf("%s's command line names no plugin:\n%s", agent, argv)
	}
	b, err := os.ReadFile(filepath.Join(strings.Trim(string(dir[1]), `'"`), "hooks", "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Hooks map[string][]struct {
			Matcher string        `json:"matcher"`
			Hooks   []hookCommand `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	for _, g := range file.Hooks["PreToolUse"] {
		if slices.Contains(strings.Split(g.Matcher, "|"), "Bash") && len(g.Hooks) == 1 {
			return g.Hooks[0]
		}
	}
	t.Fatalf("the plugin runs no one command before a Bash call:\n%s", b)
	return hookCommand{}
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

// built is a release's programs in a folder of their own, and its version.
type built struct{ version, dir string }

// releases is the release a person updates from, the latest the module proxy
// serves, and two of this tree's, stamped as the two patches after it.
func releases(ctx context.Context, t *testing.T) (release string, old, next, later built) {
	t.Helper()
	old.dir = isolate.TempDir(t)
	proxied := func(args ...string) string {
		t.Helper()
		c := exec.CommandContext(ctx, "go", args...) //nolint:gosec // this test's own words and the proxy's version
		c.Dir = old.dir                              // outside this tree's module
		c.Env = append(testkit.Clean(os.Environ()), "GOBIN="+old.dir, "GOPROXY=https://proxy.golang.org", "GOSUMDB=sum.golang.org", "GONOPROXY=", "GOFLAGS=")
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
	old.version = release
	stem, patch, _ := strings.CutLast(release, ".")
	n, err := strconv.Atoi(patch)
	if err != nil {
		t.Fatalf("the latest release is %q, not vX.Y.Z", release)
	}
	tree := func(patch int) built {
		b := built{version: stem + "." + strconv.Itoa(patch), dir: isolate.TempDir(t)}
		skeinProgram.X("main.version", b.version).Install(t, b.dir, "skein")
		enginetest.Program.X("main.version", b.version).Install(t, b.dir, "skein-engine")
		testkit.Build("cmd/skein-hook").X("main.version", b.version).Install(t, b.dir, "skein-hook")
		enginetest.Database.X("main.version", b.version).Install(t, b.dir, "skein-database")
		return b
	}
	return release, old, tree(n + 1), tree(n + 2)
}

// halfDatabase is a copy of from's programs whose skein-database is half a
// file, which no system runs.
func halfDatabase(t *testing.T, from string) string {
	t.Helper()
	dir := testkit.ShortDir(t)
	if err := os.CopyFS(dir, os.DirFS(from)); err != nil {
		t.Fatal(err)
	}
	half := filepath.Join(dir, gp.LocalFileName("skein-database"))
	fi, err := os.Stat(half)
	if err == nil {
		err = os.Truncate(half, fi.Size()/2)
	}
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// programs is the folder a person's programs are installed in. Each is
// replaced in place while it may run, and the one it replaced stays beside it
// under a name of its own.
type programs struct {
	dir   string
	moves int
	// was is where the last put moved each program it replaced.
	was map[string]string
}

func (p *programs) at(name string) string { return filepath.Join(p.dir, gp.LocalFileName(name)) }

// aside is a name beside name's program that nothing has yet.
func (p *programs) aside(name string) string {
	p.moves++
	return p.at(name) + "." + strconv.Itoa(p.moves)
}

// put installs from's programs, and moves aside the one a release before v0.8
// has none of.
func (p *programs) put(t *testing.T, from string) {
	t.Helper()
	p.was = map[string]string{}
	for _, name := range []string{"skein", "skein-engine", "skein-hook", "skein-database"} {
		file, aside := p.at(name), p.aside(name)
		runs := there(t, file)
		b, err := os.ReadFile(filepath.Join(from, gp.LocalFileName(name)))
		switch {
		case errors.Is(err, fs.ErrNotExist) && name == "skein-database":
			if !runs {
				continue
			}
			err = os.Rename(file, aside)
		case err != nil:
		case !runs:
			isolate.Program(t, file, b)
			continue
		case isLink(file): // into an app, where nothing is swapped
			if err = os.Rename(file, aside); err == nil {
				isolate.Program(t, file, b)
			}
		default:
			isolate.Program(t, file+".new", b)
			err = filewrite.Swap(file, file+".new", aside)
		}
		if err != nil {
			t.Fatal(err)
		}
		p.was[name] = aside
	}
}

// putApp installs from's programs in an app, as a macOS archive holds them:
// each but skein in a bundle of its own, under the name a person is shown, and
// a link to it where the plain program was. Where a program's file has an
// ending, no release has an app, and it is put.
func (p *programs) putApp(t *testing.T, from string) {
	t.Helper()
	if gp.LocalFileName("skein") != "skein" {
		p.put(t, from)
		return
	}
	p.was = map[string]string{}
	for _, part := range skeinprograms.All() {
		b, err := os.ReadFile(filepath.Join(from, part.Name))
		if err != nil {
			t.Fatal(err)
		}
		in := isolate.InApp(t, part.Name)
		if err := os.MkdirAll(filepath.Dir(filepath.Join(p.dir, in)), 0o750); err != nil {
			t.Fatal(err)
		}
		isolate.Program(t, filepath.Join(p.dir, in), b)
		if file := p.at(part.Name); there(t, file) {
			p.was[part.Name] = p.aside(part.Name)
			err = os.Rename(file, p.was[part.Name])
		}
		if err := errors.Join(err, os.Symlink(in, p.at(part.Name))); err != nil {
			t.Fatal(err)
		}
	}
}

// isLink is whether file is a link.
func isLink(file string) bool {
	_, err := os.Readlink(file)
	return err == nil
}

// putBack puts back what the last put replaced, and moves aside what it added.
func (p *programs) putBack(t *testing.T) {
	t.Helper()
	for _, name := range []string{"skein", "skein-engine", "skein-hook", "skein-database"} {
		file, aside := p.at(name), p.aside(name)
		var err error
		if was, ok := p.was[name]; ok {
			err = filewrite.Swap(file, was, aside)
		} else {
			err = os.Rename(file, aside)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

// there is whether file is.
func there(t *testing.T, file string) bool {
	t.Helper()
	_, err := os.Lstat(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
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
