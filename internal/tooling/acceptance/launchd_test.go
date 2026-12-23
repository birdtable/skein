package acceptance

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// #138, through the binary: up --apply --watch on macOS hands the fleet to
// the Engine, writes the Engine's launchd agent and loads it through
// launchctl, here the fake, and returns 0; doctor no longer says the fleet
// is not handed over. With the unit loaded and its Engine stopped, nothing
// at its socket, a dry up says it would start dev.skein.engine and has
// launchd start nothing (R1), and up --apply has launchd kickstart it and
// says so in one line before its round; stopped again, the hook's events in
// an agent's session call launchd not once. down --apply, the last fleet gone,
// takes tidy off the Engine's list, so doctor says again that it is not
// handed over, and leaves the Engine loaded and its plist, which every
// fleet shares.
//
// What it costs when this fails: after a reboot no watch comes back, and
// nothing wakes or restarts an agent until a person starts one by hand; or
// after the Engine stops, a person's up leaves every fleet's worker down,
// saying nothing.
func TestUpWatchHandsTheWatchToLaunchdAndDownTakesItBack(t *testing.T) {
	t.Parallel()
	if goruntime.GOOS != "darwin" {
		t.Skip("launchd is macOS's")
	}
	dir, env, run := unkeptFleetMachine(t)
	engineBesideSkein(t, env)
	env["SKEIN_FAKE_LAUNCHCTL_DIR"] = t.TempDir()
	env["XDG_STATE_HOME"] = testkit.ShortDir(t)  // the Engine's socket is in it, held to a socket path's length
	env["XDG_RUNTIME_DIR"] = testkit.ShortDir(t) // the Engine's socket is in it, held to a socket path's length
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	plist := filepath.Join(clitest.Home(t), "Library", "LaunchAgents", "dev.skein.engine.plist")
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	stopLoose := launchdsEngine(t, dir, env) // a command's, before the unit is loaded
	if r := run("doctor"); !strings.Contains(r.Out(), "the Engine isn't keeping tidy") {
		t.Errorf("doctor before: exit %d:\n%s", r.Code, r.Out())
	}
	stopLoose()
	r, stopEngine := upAsLaunchdRunsIt(t, dir, env, run, "fleet", "start", "--apply", "--watch")
	if r.Code != 0 || !strings.Contains(r.Out(), "runs in the Engine's worker under launchd") {
		t.Fatalf("up --apply --watch: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := os.Stat(plist); err != nil {
		t.Fatalf("no plist: %v", err)
	}
	if r := run("doctor"); strings.Contains(r.Out(), "the Engine isn't keeping tidy") {
		t.Errorf("doctor after: exit %d:\n%s", r.Code, r.Out())
	}
	job := filepath.Join(env["SKEIN_FAKE_LAUNCHCTL_DIR"], "jobs", "dev.skein.engine")
	loaded, err := os.ReadFile(job)
	if err != nil {
		t.Fatalf("the Engine's unit is not loaded: %v", err)
	}
	unit, _, _ := strings.Cut(string(loaded), "\n")
	stopEngine()
	if err := os.WriteFile(job, []byte(unit+"\n0\n"), 0o600); err != nil { // loaded, and its Engine stopped
		t.Fatal(err)
	}
	since := func() string {
		t.Helper()
		calls, _ := os.ReadFile(filepath.Join(env["SKEIN_FAKE_LAUNCHCTL_DIR"], "calls.log"))
		return string(calls)
	}
	before := since()
	if r := run("fleet", "start", "--dry-run"); !strings.Contains(r.Out(), "would start") || !strings.Contains(r.Out(), "dev.skein.engine") {
		t.Errorf("a dry up: exit %d, want it to say it would start dev.skein.engine:\n%s", r.Code, r.Out())
	}
	if calls := strings.TrimPrefix(since(), before); strings.Contains(calls, "kickstart") {
		t.Errorf("a dry up had launchd start the Engine:\n%s", calls)
	}
	before = since()
	if r := run("fleet", "start", "--apply"); !strings.Contains(r.Out(), "start      dev.skein.engine  the Engine, which does not answer on its socket") {
		t.Errorf("up --apply: exit %d, want it to say it starts the Engine:\n%s", r.Code, r.Out()) // its exit is its round's: builder has no remote here
	}
	if calls := strings.TrimPrefix(since(), before); !strings.Contains(calls, "kickstart") || !strings.Contains(calls, "/dev.skein.engine") {
		t.Errorf("up --apply did not have launchd start the Engine:\n%s", calls)
	}
	if err := os.WriteFile(job, []byte(unit+"\n0\n"), 0o600); err != nil { // stopped again
		t.Fatal(err)
	}
	agent := map[string]string{"SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "builder", "CLAUDE_PID": ""} // builder's session, as skein starts it
	maps.Copy(agent, env)
	before = since()
	const session = `"session_id":"0f1e2d3c-4b5a-4968-8776-655443322110"`
	for _, h := range []struct{ event, payload string }{
		{"SessionStart", `{` + session + `,"source":"startup"}`},
		{"UserPromptSubmit", `{` + session + `,"prompt":"go on"}`},
		{"PostToolUse", `{` + session + `,"tool_name":"Bash","tool_input":{"command":"true"}}`},
		{"Stop", `{` + session + `}`},
		{"SessionEnd", `{` + session + `,"reason":"exit"}`},
	} {
		if r := clitest.RunStdin(t, dir, agent, h.payload, "hook", "claude", h.event); r.Code != 0 {
			t.Errorf("hook claude %s: exit %d:\n%s", h.event, r.Code, r.Out())
		}
	}
	if calls := strings.TrimPrefix(since(), before); calls != "" {
		t.Errorf("the hook's events, the Engine stopped, called launchd, which only a person's command may:\n%s", calls)
	}
	launchctl := filepath.Join(env["SKEIN_FAKE_LAUNCHCTL_DIR"], "calls.log")
	if r := run("fleet", "stop", "--apply"); !strings.Contains(r.Out(), "the Engine is down, so it was not told to let tidy go") {
		t.Errorf("fleet stop --apply, the Engine down: exit %d, want it to say the Engine was not told:\n%s", r.Code, r.Out())
	}
	launchdsEngine(t, dir, env) // launchd's, started again
	if owned := engineFleets(t, env); len(owned) != 1 || owned[0].Name != "tidy" {
		t.Errorf("a stop with the Engine down took tidy off the Engine's list: %+v", owned)
	}
	upped, _ := os.ReadFile(launchctl)
	if r := run("fleet", "stop", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "the Engine let tidy go") {
		t.Fatalf("fleet stop --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := os.Stat(plist); err != nil {
		t.Errorf("down took the Engine's plist, which every fleet shares: %v", err)
	}
	b, _ := os.ReadFile(launchctl)
	if since := strings.TrimPrefix(string(b), string(upped)); !strings.Contains(string(upped), "bootstrap gui/") || strings.Contains(since, "bootout") {
		t.Errorf("launchctl calls, the Engine loaded by up and not booted out by down:\n%s", b)
	}
	if owned := engineFleets(t, env); len(owned) != 0 {
		t.Errorf("down left tidy on the Engine's list: %+v", owned)
	}
	if r := run("doctor"); !strings.Contains(r.Out(), "the Engine isn't keeping tidy") {
		t.Errorf("doctor after down: exit %d:\n%s", r.Code, r.Out())
	}
}

// launchdsEngine starts skein-engine on env's state folder, as the unit the
// fake launchctl holds loaded would have it run, which the fake does not:
// up --apply --watch hands its fleet over once the Engine answers, and down
// takes it off only through it. It is stopped when t ends, or sooner by the
// stop returned.
func launchdsEngine(t *testing.T, dir string, env map[string]string) (stop func()) {
	t.Helper()
	enginetest.MachineOfItsOwn(t, env)
	return enginetest.AsService(t, dir, env)
}

// upAsLaunchdRunsIt runs args, an up that loads the Engine's unit, and
// starts skein-engine once the fake launchctl or systemctl holds the unit
// loaded, as the login service runs a job it loads, which the fakes do not:
// the up waits for the Engine to answer before it hands its fleet over. An
// up that loads no unit starts none. stop stops the Engine it started.
func upAsLaunchdRunsIt(t *testing.T, dir string, env map[string]string, run func(args ...string) clitest.Result, args ...string) (r clitest.Result, stop func()) {
	t.Helper()
	return upAsTheServiceRuns(t, env, run, func() func() { return enginetest.AsService(t, dir, env) }, args...)
}

// upAsTheServiceRuns is upAsLaunchdRunsIt with service, which starts the
// skein-engine the loaded unit stands for and gives its stop.
func upAsTheServiceRuns(t *testing.T, env map[string]string, run func(args ...string) clitest.Result, service func() (stop func()), args ...string) (r clitest.Result, stop func()) {
	t.Helper()
	enginetest.MachineOfItsOwn(t, env)
	loadedBefore := unitLoaded(env)
	done := make(chan clitest.Result, 1)
	go func() { done <- run(args...) }()
	stop = func() {}
	for {
		select {
		case r = <-done:
			return r, stop
		case <-time.After(50 * time.Millisecond):
		}
		if !loadedBefore && unitLoaded(env) {
			stop = service()
			return <-done, stop
		}
	}
}

// unitLoaded is whether env's fake launchctl or systemctl holds the
// Engine's unit loaded.
func unitLoaded(env map[string]string) bool {
	for dir, job := range map[string]string{
		env["SKEIN_FAKE_LAUNCHCTL_DIR"]: filepath.Join("jobs", spec.EngineLaunchAgent),
		env["SKEIN_FAKE_SYSTEMCTL_DIR"]: filepath.Join("units", spec.EngineSystemdUnit),
	} {
		if dir == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, job)); err == nil {
			return true
		}
	}
	return false
}

// keptByTheEngine hands tidy to the Engine as a person does, up --apply
// --watch, whose worker then makes the fleet's rounds, and is that worker's
// log as it stands at each call. Where a login service runs the Engine, the
// one enginetest.Start started is stopped by that up, and the unit's takes
// its place, with env as it is now: enginetest.Stop stops whichever runs.
func keptByTheEngine(t *testing.T, dir string, env map[string]string, run func(args ...string) clitest.Result) (log func() string) {
	t.Helper()
	handedOver(t, "tidy", env, run, func() func() { return enginetest.AsService(t, dir, env) })
	return func() string { return readFile(filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "watch.log")) }
}

// handedOver hands project to the Engine by its up --apply --watch, which
// run runs in the project's folder, and fails t where the Engine does not
// own it then. service starts the login service's Engine, as
// upAsTheServiceRuns has it.
func handedOver(t *testing.T, project string, env map[string]string, run func(args ...string) clitest.Result, service func() (stop func())) {
	t.Helper()
	for _, fake := range []string{"SKEIN_FAKE_LAUNCHCTL_DIR", "SKEIN_FAKE_SYSTEMCTL_DIR"} {
		if env[fake] == "" { // one for the case: each run has its own otherwise, and none finds the unit another loaded
			env[fake] = isolate.TempDir(t)
		}
	}
	r, _ := upAsTheServiceRuns(t, env, run, service, "fleet", "start", "--apply", "--watch")
	if r.Code != 0 {
		t.Fatalf("up --apply --watch: exit %d:\n%s\nthe Engine said:\n%s", r.Code, r.Out(), enginetest.Output(env))
	}
	owned := engineFleets(t, env)
	if !slices.ContainsFunc(owned, func(f spec.EngineFleet) bool { return f.Name == project }) {
		t.Fatalf("up --apply --watch did not hand %s to the Engine: %+v\n%s", project, owned, r.Out())
	}
}

// engineAgain starts the Engine on env again after a case stopped it: as the
// login service does where it holds the unit loaded, and where none does as a
// person does, skein engine start.
func engineAgain(t *testing.T, dir string, env map[string]string) {
	t.Helper()
	if unitLoaded(env) {
		launchdsEngine(t, dir, env)
		return
	}
	enginetest.Again(t, dir, env)
}

// engineFleets is what the Engine of env's state folder owns, read through
// its door.
func engineFleets(t *testing.T, env map[string]string) []spec.EngineFleet {
	t.Helper()
	owned, err := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein")).Fleets(t.Context())
	if err != nil {
		t.Fatalf("the Engine's list: %v", err)
	}
	return owned.Fleets
}

// plistString is the string under key in a plist launchd reads, "" for none.
func plistString(plist, key string) string {
	m := regexp.MustCompile(`<key>` + regexp.QuoteMeta(key) + `</key>\s*<string>([^<]*)</string>`).FindStringSubmatch(plist)
	if m == nil {
		return ""
	}
	return m[1]
}

// plistEnv is a plist's EnvironmentVariables, as KEY=value.
func plistEnv(plist string) []string {
	_, dict, _ := strings.Cut(plist, "<key>EnvironmentVariables</key>")
	dict, _, _ = strings.Cut(dict, "</dict>")
	var out []string
	for _, m := range regexp.MustCompile(`<key>([^<]*)</key>\s*<string>([^<]*)</string>`).FindAllStringSubmatch(dict, -1) {
		out = append(out, m[1]+"="+m[2])
	}
	return out
}

// #206, e2e on #164's live case: a fleet on a tmux of its own (SKEIN_TMUX,
// here the fake) is handed to the Engine, and the Engine, run as launchd
// runs it, with its plist's environment and nothing else, in its plist's
// folder, runs the fleet's worker in the roster's folder with the settings
// the up that handed it over had, which starts its agent through that tmux.
// A watch with PATH, HOME and XDG_ only, in ".", saw none of the fleet's
// sessions and started nothing.
//
// What it costs when this fails: after a reboot the Engine runs and the
// fleet's agents don't, on any fleet off tmux's default server.
func TestALaunchdWatchStartsAPrivateTmuxFleetsAgents(t *testing.T) {
	t.Parallel()
	if goruntime.GOOS != "darwin" {
		t.Skip("launchd is macOS's")
	}
	dir, env, run := unkeptFleetMachine(t)
	engineBesideSkein(t, env)
	env["SKEIN_FAKE_LAUNCHCTL_DIR"] = t.TempDir()
	root := filepath.Dir(env["SKEIN_FAKE_LAUNCHCTL_DIR"]) // every folder of this test's
	env["XDG_STATE_HOME"] = testkit.ShortDir(t)           // the Engine records its socket there
	env["XDG_RUNTIME_DIR"] = testkit.ShortDir(t)          // the Engine's socket is in it, held to a socket path's length
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	r, stopEngine := upAsLaunchdRunsIt(t, dir, env, run, "fleet", "start", "--apply", "--watch")
	if r.Code != 0 || !strings.Contains(r.Out(), "runs in the Engine's worker under launchd") {
		t.Fatalf("up --apply --watch: exit %d:\n%s", r.Code, r.Out())
	}
	listed := engineFleets(t, env)
	stopEngine() // the plist's own Engine, below, owns the fleet again from the machine's database
	b, err := os.ReadFile(filepath.Join(clitest.Home(t), "Library", "LaunchAgents", "dev.skein.engine.plist"))
	if err != nil {
		t.Fatal(err)
	}
	plist := string(b)
	if len(listed) != 1 {
		t.Fatalf("the Engine's list: %+v", listed)
	}
	folder, _ := filepath.EvalSymlinks(dir)
	if f := listed[0]; f.Name != "tidy" || filepath.Dir(f.File) != folder {
		t.Errorf("the Engine's list names %+v, want tidy in the roster's folder %s", f, folder)
	}
	// Without SKEIN_TMUX the watch would run the machine's tmux: never in a test.
	for k, want := range map[string]string{"SKEIN_TMUX": env["SKEIN_TMUX"], "SKEIN_CLAUDE": clitest.Claude(t), "CLAUDE_CONFIG_DIR": env["CLAUDE_CONFIG_DIR"]} {
		if got := listed[0].Env[k]; got != want {
			t.Fatalf("the fleet is handed with %s=%q, the up had %q: %v", k, got, want, listed[0].Env)
		}
		if strings.Contains(plist, "<key>"+k+"</key>") {
			t.Errorf("the Engine's plist carries the fleet's %s:\n%s", k, plist)
		}
	}

	args := regexp.MustCompile(`<string>([^<]*)</string>`).FindAllStringSubmatch(strings.SplitN(strings.SplitN(plist, "<key>ProgramArguments</key>", 2)[1], "</array>", 2)[0], -1)
	argv := make([]string, 0, len(args))
	for _, a := range args {
		argv = append(argv, a[1])
	}
	// launchd's own: the plist's line, skein-engine beside skein, its
	// environment, and its label; the fakes' folders, which are the test's,
	// not skein's
	c := exec.Command(argv[0], argv[1:]...) //nolint:gosec,noctx // the plist's own line, stopped below
	c.Dir = plistString(plist, "WorkingDirectory")
	c.Env = append(plistEnv(plist), "XPC_SERVICE_NAME=dev.skein.engine", "NO_COLOR=1",
		"SKEIN_FAKE_TMUX_DIR="+env["SKEIN_FAKE_TMUX_DIR"], "SKEIN_CSWAP_DIR="+filepath.Join(t.TempDir(), "no-switcher"))
	var out strings.Builder
	c.Stdout, c.Stderr = &out, &out
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer settle(t, c, root, &out, filepath.Join(env["XDG_STATE_HOME"], "skein", "engine", "engine.log"))
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		// the session whole, its entry in the config home's list, so the
		// Engine's end cuts no fake tmux off mid-write in the test's folders
		if agents, _ := os.ReadFile(filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-agents.json")); strings.Contains(calls(t, env), "new-session") && strings.Contains(string(agents), `"sessionId"`) {
			return
		}
	}
	crash, _ := os.ReadFile(filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "watch.crash.log"))
	t.Errorf("the Engine launchd runs started no agent:\n%s\n%s\n%s", out.String(), crash, calls(t, env))
}

// settle stops the Engine c as launchd does, and fails t when a process
// naming root, this test's folders, runs on after it, but the fake
// sessions' holds, which end with their folders: the Engine ends each
// fleet's worker before it ends itself, and an orphaned one writes in the
// folders as the test removes them. said is what the Engine said on its
// streams and log its day log, which holds them where the unit's
// environment hands them over, as launchd's does.
func settle(t *testing.T, c *exec.Cmd, root string, said *strings.Builder, log string) {
	t.Helper()
	_ = c.Process.Signal(os.Interrupt)
	_ = c.Wait()
	logged, _ := os.ReadFile(log)
	if all := said.String() + string(logged); !strings.Contains(all, "worker is ended") {
		t.Errorf("the Engine ended without ending its fleet's worker:\n%s", all)
	}
	deadline := time.After(30 * time.Second)
	for {
		lines, err := proc.CmdlinesContext(t.Context())
		if len(lines) == 0 { // some may be unread, but not all: this test is one
			t.Errorf("whether a process of the Engine's runs on is unread: %v", err)
			return
		}
		busy := ""
		for _, p := range lines {
			if l := strings.Join(p.Argv, " "); strings.Contains(l, root) && !strings.Contains(l, "--standin-hold") {
				busy = fmt.Sprintf("%d %s", p.Pid, l)
			}
		}
		if busy == "" {
			return
		}
		select {
		case <-deadline:
			t.Errorf("a process of the Engine's runs on after it: %s\nthe Engine said:\n%s", busy, said)
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// #206: the Engine outlives the shell that handed it the fleet, so up
// --watch says which Claude config home the fleet's watch will run with, in
// its dry run and where --apply hands the fleet over: CLAUDE_CONFIG_DIR as
// this shell has it, or the default home, and then neither the Engine's
// plist nor the fleet's entry in its list carries CLAUDE_CONFIG_DIR.
//
// What it costs when this fails: a shell on another config home writes a
// login item that runs the fleet's watch on it from then on, and nothing
// said so.
func TestUpWatchSaysWhichConfigHomeItsWatchRunsWith(t *testing.T) {
	t.Parallel()
	if goruntime.GOOS != "darwin" {
		t.Skip("launchd is macOS's")
	}
	dir, env, run := unkeptFleetMachine(t)
	engineBesideSkein(t, env)
	env["SKEIN_FAKE_LAUNCHCTL_DIR"] = t.TempDir()
	env["XDG_STATE_HOME"] = testkit.ShortDir(t)  // the Engine records its socket there
	env["XDG_RUNTIME_DIR"] = testkit.ShortDir(t) // the Engine's socket is in it, held to a socket path's length
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	plist := filepath.Join(clitest.Home(t), "Library", "LaunchAgents", "dev.skein.engine.plist")
	home := "the fleet's worker runs with CLAUDE_CONFIG_DIR=" + env["CLAUDE_CONFIG_DIR"]
	if r := run("fleet", "start", "--watch", "--dry-run"); !strings.Contains(r.Out(), home) {
		t.Errorf("up --watch's dry run with CLAUDE_CONFIG_DIR set: exit %d, no %q:\n%s", r.Code, home, r.Out())
	}
	if r, _ := upAsLaunchdRunsIt(t, dir, env, run, "fleet", "start", "--apply", "--watch"); r.Code != 0 || !strings.Contains(r.Out(), home) {
		t.Fatalf("up --apply --watch with CLAUDE_CONFIG_DIR set: exit %d, want %q:\n%s", r.Code, home, r.Out())
	}
	if r := run("fleet", "stop", "--apply"); r.Code != 0 {
		t.Fatalf("down --apply: exit %d:\n%s", r.Code, r.Out())
	}

	env["CLAUDE_CONFIG_DIR"] = ""
	const def = "the fleet's worker runs with the default config home"
	if r := run("fleet", "start", "--watch", "--dry-run"); !strings.Contains(r.Out(), def) {
		t.Errorf("up --watch's dry run with CLAUDE_CONFIG_DIR unset: exit %d, no %q:\n%s", r.Code, def, r.Out())
	}
	if r := run("fleet", "start", "--apply", "--watch"); r.Code != 0 || !strings.Contains(r.Out(), def) {
		t.Fatalf("up --apply --watch with CLAUDE_CONFIG_DIR unset: exit %d, want %q:\n%s", r.Code, def, r.Out())
	}
	b, err := os.ReadFile(plist) //nolint:gosec // the test's own folder
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range plistEnv(string(b)) {
		if strings.HasPrefix(kv, "CLAUDE_CONFIG_DIR=") {
			t.Errorf("with CLAUDE_CONFIG_DIR unset the plist carries %s:\n%s", kv, b)
		}
	}
	listed := engineFleets(t, env)
	if len(listed) != 1 {
		t.Fatalf("the Engine's list: %+v", listed)
	}
	if v, ok := listed[0].Env["CLAUDE_CONFIG_DIR"]; ok {
		t.Errorf("with CLAUDE_CONFIG_DIR unset the fleet is handed with it: %q", v)
	}
}

// A watched up hands its fleet to the Engine's login unit when the unit's
// TMPDIR is not the shell's. With no runtime folder, the sockets folder is
// under TMPDIR: the Engine a command started from the shell recorded its
// socket under the shell's TMPDIR, and that record stays once it stops. The
// unit's Engine, run with another TMPDIR as launchd runs it, records its own,
// and the up finds it there and hands the fleet over.
//
// What it costs when this fails: up --apply --watch waits out the Engine's
// whole start on the socket the shell's Engine left, and refuses the
// hand-over while the unit's Engine answers (e2e, on the v0.4.0 binary).
func TestUpWatchHandsOverToAUnitWhoseTMPDIRIsNotTheShells(t *testing.T) {
	t.Parallel()
	if goruntime.GOOS != "darwin" { //nolint:forbidigo // launchd is macOS's, and the case drives its fake launchctl
		t.Skip("launchd is macOS's") //nolint:forbidigo // launchd is macOS's: no other system loads its unit
	}
	dir, env, run := unkeptFleetMachine(t)
	engineBesideSkein(t, env)
	env["SKEIN_FAKE_LAUNCHCTL_DIR"] = testkit.ShortDir(t)
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the socket's record is in it
	env["XDG_RUNTIME_DIR"] = ""                 // none, as on macOS, so the socket's folder is under TMPDIR
	env["TMPDIR"] = testkit.ShortDir(t)         // the shell's, short enough for a socket's path
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		log, _ := os.ReadFile(filepath.Join(env["XDG_STATE_HOME"], "skein", "engine", "engine.log"))
		t.Fatalf("setup: exit %d:\n%s\nthe Engine's log:\n%s", r.Code, r.Out(), log)
	}
	launchdsEngine(t, dir, env)() // a command's Engine, under the shell's TMPDIR, stopped: its record stays
	unit := maps.Clone(env)
	unit["TMPDIR"] = testkit.ShortDir(t) // launchd's
	r, stop := upAsLaunchdRunsIt(t, dir, unit, run, "fleet", "start", "--apply", "--watch")
	defer stop()
	if r.Code != 0 || !strings.Contains(r.Out(), "runs in the Engine's worker under launchd") {
		t.Fatalf("up --apply --watch with the unit's TMPDIR not the shell's: exit %d:\n%s", r.Code, r.Out())
	}
	rec, err := os.ReadFile(door.RecordFile(filepath.Join(env["XDG_STATE_HOME"], "skein")))
	if err != nil || !strings.Contains(string(rec), filepath.Base(unit["TMPDIR"])) {
		t.Errorf("the socket's record %q (%v) does not name the unit's TMPDIR %s: the case did not move the socket", rec, err, unit["TMPDIR"])
	}
	if owned := engineFleets(t, env); len(owned) != 1 || owned[0].Name != "tidy" {
		t.Errorf("the Engine owns %+v, want tidy handed over", owned)
	}
}
