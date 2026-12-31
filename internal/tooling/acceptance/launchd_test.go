package acceptance

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"
	gp "github.com/birdtable/go-proc/service"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/service"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// #138, through the binary: fleet start on macOS hands the fleet to the
// Engine and writes no launchd agent, which only engine enable does; doctor
// no longer says the Engine doesn't look after the fleet. A fleet start beside
// an Engine that runs, its unit loaded or not, neither unloads, loads nor runs
// it. With the unit loaded and its Engine stopped, nothing
// at its socket, a dry up says it would start dev.skein.engine and has
// launchd start nothing (R1), and up unloads the unit, loads it and
// runs it, which goes past the unit's pause, and
// says so in one line before its round; stopped again, the hook's events in
// an agent's session call launchd not once. fleet stop takes tidy off the
// Engine's list, so doctor says again that it is not looked after, and leaves the Engine loaded and its plist, which every
// fleet shares.
//
// What it costs when this fails: after a reboot no watch comes back, and
// nothing wakes or restarts an agent until a person starts one by hand; or
// after the Engine stops, a person's up leaves every fleet's worker down,
// saying nothing; or one fleet's start or stop takes down the Engine that
// every fleet's hooks ask.
func TestAStartAndAStopLeaveTheLaunchdAgentAsItIs(t *testing.T) {
	t.Parallel()
	onlyLaunchd(t)
	dir, env, run := unkeptFleetMachine(t)
	engineBesideSkein(t, env)
	env["SKEIN_FAKE_LAUNCHCTL_DIR"] = t.TempDir()
	env[clitest.VarState] = testkit.ShortDir(t) // the Engine's socket is in it, held to a socket path's length
	env[clitest.VarRun] = testkit.ShortDir(t)   // the Engine's socket is in it, held to a socket path's length
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "init"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	stopEngine := launchdsEngine(t, dir, env)
	if r := run("doctor"); !strings.Contains(r.Out(), "the Engine isn't looking after tidy") {
		t.Errorf("doctor before: exit %d:\n%s", r.Code, r.Out())
	}
	launchctl := filepath.Join(env["SKEIN_FAKE_LAUNCHCTL_DIR"], "calls.log")
	leavesTheUnit(t, launchctl, "a fleet start beside an Engine that runs", func() {
		if owned := handedOver(t, env, run); !slices.Equal(owned, []string{"tidy"}) {
			t.Fatalf("fleet start left the Engine with %v, want tidy", owned)
		}
	})
	if _, err := os.Stat(enginePlist(t)); err == nil {
		t.Error("fleet start wrote the Engine's login unit, which only engine enable does")
	}
	if r := run("doctor"); strings.Contains(r.Out(), "the Engine isn't looking after tidy") {
		t.Errorf("doctor after: exit %d:\n%s", r.Code, r.Out())
	}
	plist := atLogin(t, env, run, os.Getpid())
	job := filepath.Join(env["SKEIN_FAKE_LAUNCHCTL_DIR"], "jobs", "dev.skein.engine")
	loaded, err := os.ReadFile(job)
	if err != nil {
		t.Fatalf("the Engine's unit is not loaded: %v", err)
	}
	unit, _, _ := strings.Cut(string(loaded), "\n")
	if calls := readFile(launchctl); slices.Contains(unitCalls(calls), "bootstrap") {
		t.Errorf("fleet init, the first start or engine enable loaded the Engine's unit, which only the next login does:\n%s", calls)
	}
	leavesTheUnit(t, launchctl, "a fleet start beside an Engine that runs from its unit", func() { handedOver(t, env, run) })
	stopEngine()
	if err := os.WriteFile(job, []byte(unit+"\n0\n"), 0o600); err != nil { // loaded, and its Engine stopped
		t.Fatal(err)
	}
	leavesTheUnit(t, launchctl, "a dry up", func() {
		if r := run("fleet", "start", "--dry-run"); !strings.Contains(r.Out(), "would start") || !strings.Contains(r.Out(), "dev.skein.engine") {
			t.Errorf("a dry up: exit %d, want it to say it would start dev.skein.engine:\n%s", r.Code, r.Out())
		}
	})
	before := readFile(launchctl)
	if r := run("fleet", "start"); !strings.Contains(r.Out(), "start      dev.skein.engine  the Engine, which does not answer on its socket") {
		t.Errorf("up: exit %d, want it to say it starts the Engine:\n%s", r.Code, r.Out()) // its exit is its round's: builder has no remote here
	}
	if calls := strings.TrimPrefix(readFile(launchctl), before); !startedAnew(unitCalls(calls)) || !strings.Contains(calls, "/dev.skein.engine") {
		t.Errorf("up did not have launchd unload the stopped Engine's unit, load it and run it, in that order:\n%s", calls)
	}
	if err := os.WriteFile(job, []byte(unit+"\n0\n"), 0o600); err != nil { // stopped again
		t.Fatal(err)
	}
	agent := map[string]string{"SKEIN_FLEET": "tidy", "SKEIN_AGENT": "builder-1", "CLAUDE_PID": ""} // builder's session, as skein starts it
	maps.Copy(agent, env)
	before = readFile(launchctl)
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
	if calls := strings.TrimPrefix(readFile(launchctl), before); calls != "" {
		t.Errorf("the hook's events, the Engine stopped, called launchd, which only a person's command may:\n%s", calls)
	}
	// launchd's, started again, and its unit has a process
	launchdsEngine(t, dir, env)
	if err := os.WriteFile(job, fmt.Appendf(nil, "%s\n%d\n", unit, os.Getpid()), 0o600); err != nil {
		t.Fatal(err)
	}
	if owned := engineFleets(t, env); len(owned) != 1 || owned[0].Name != "tidy" {
		t.Errorf("the Engine started again does not own tidy: %+v", owned)
	}
	leavesTheUnit(t, launchctl, "fleet stop", func() {
		if r := run("fleet", "stop"); r.Code != 0 {
			t.Fatalf("fleet stop: exit %d:\n%s", r.Code, r.Out())
		}
	})
	if _, err := os.Stat(plist); err != nil {
		t.Errorf("fleet stop took the Engine's plist, which every fleet shares: %v", err)
	}
	if owned := engineFleets(t, env); len(owned) != 0 {
		t.Errorf("fleet stop left tidy on the Engine's list: %+v", owned)
	}
	if r := run("doctor"); !strings.Contains(r.Out(), "the Engine isn't looking after tidy") {
		t.Errorf("doctor after the stop: exit %d:\n%s", r.Code, r.Out())
	}
}

// unitCalls are the calls of the fake launchctl's log that unload, load or run
// a unit, each by its name alone, in their order.
func unitCalls(log string) []string {
	var out []string
	for line := range strings.Lines(log) {
		if name, _, _ := strings.Cut(strings.TrimSpace(line), " "); slices.Contains([]string{"bootout", "bootstrap", "kickstart"}, name) {
			out = append(out, name)
		}
	}
	return out
}

// leavesTheUnit runs do, called what, and fails t where it had launchd unload,
// load or run a unit: launchctl is the fake's log.
func leavesTheUnit(t *testing.T, launchctl, what string, do func()) {
	t.Helper()
	before := readFile(launchctl)
	do()
	if calls := strings.TrimPrefix(readFile(launchctl), before); len(unitCalls(calls)) != 0 {
		t.Errorf("%s unloaded, loaded or ran the Engine's unit, which every fleet shares:\n%s", what, calls)
	}
}

// startedAnew is whether calls unload a unit before anything else, then load
// it, and run it last. A run may be asked for between the two: go-proc/service
// asks once, is told that no such unit is loaded, and loads it.
func startedAnew(calls []string) bool {
	return len(calls) > 0 && calls[0] == "bootout" && slices.Contains(calls, "bootstrap") && calls[len(calls)-1] == "kickstart"
}

// launchdsEngine starts skein-engine on env's state folder, as the unit the
// fake launchctl holds loaded would have it run, which the fake does not: a
// start hands its fleet over only through it, and a stop takes it off. It is stopped when t ends, or sooner by the
// stop returned.
func launchdsEngine(t *testing.T, dir string, env map[string]string) (stop func()) {
	t.Helper()
	enginetest.MachineOfItsOwn(t, env)
	return enginetest.AsService(t, dir, env)
}

// onlyLaunchd skips t where go-proc/service drives another login service: the
// case has skein talk to a fake launchctl, which only launchd's host runs.
func onlyLaunchd(t *testing.T) {
	t.Helper()
	if service.New().Manager() != spec.ManagerLaunchd {
		t.Skipf("go-proc/service drives %s here, and launchctl is launchd's", gp.HostManager()) //nolint:forbidigo // tests.admission.5: go-proc/service drives the manager it runs under alone
	}
}

// enginePlist is the file of the Engine's login unit in the case's own home, by
// the name the login service gives it.
func enginePlist(t *testing.T) string {
	t.Helper()
	unit, err := service.New().UnitFile(spec.EngineLaunchAgent)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(clitest.Home(t), "Library", "LaunchAgents", filepath.Base(unit))
}

// tempAt has a run under env keep its temp files in dir, by whichever
// variables this system reads for it.
func tempAt(t *testing.T, env map[string]string, dir string) {
	t.Helper()
	vars, err := proc.TempEnv(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range vars {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
}

// atLogin turns start at login on, and has the fake launchctl hold the
// Engine's unit loaded as the next login does, its Engine running as pid, 0
// for one that does not run. It is the unit's plist.
func atLogin(t *testing.T, env map[string]string, run func(args ...string) clitest.Result, pid int) string {
	t.Helper()
	if r := run("engine", "enable"); r.Code != 0 {
		t.Fatalf("engine enable: exit %d:\n%s", r.Code, r.Out())
	}
	plist := enginePlist(t)
	if _, err := os.Stat(plist); err != nil {
		t.Fatalf("engine enable wrote no plist: %v", err)
	}
	writeFile(t, filepath.Join(env["SKEIN_FAKE_LAUNCHCTL_DIR"], "jobs", spec.EngineLaunchAgent), fmt.Sprintf("%s\n%d\n", plist, pid))
	return plist
}

// keptByTheEngine starts tidy as a person does, fleet start, after which the
// Engine's worker makes the fleet's rounds, and is that worker's log as it
// stands at each call. The Engine enginetest.Start started is stopped first
// and another takes its place, with env as it is now: enginetest.Stop stops
// whichever runs.
func keptByTheEngine(t *testing.T, dir string, env map[string]string, run func(args ...string) clitest.Result) (log func() string) {
	t.Helper()
	enginetest.Stop(t, env)
	launchdsEngine(t, dir, env)
	handedOver(t, env, run)
	return func() string { return readFile(filepath.Join(env[clitest.VarState], "skein", "tidy", "watch.log")) }
}

// handedOver starts the fleet of the folder run runs in, and is the names of
// the fleets the Engine owns then, failing t where it owns none. The start's
// own exit is its round's, so a case with an agent queued or refused hands
// over too.
func handedOver(t *testing.T, env map[string]string, run func(args ...string) clitest.Result) (owned []string) {
	t.Helper()
	r := run("fleet", "start")
	for _, f := range engineFleets(t, env) {
		owned = append(owned, f.Name)
	}
	if len(owned) == 0 {
		t.Fatalf("fleet start, exit %d, handed the Engine no fleet:\n%s\nthe Engine said:\n%s", r.Code, r.Out(), enginetest.Output(env))
	}
	return owned
}

// engineAgain starts the Engine on env again after a case stopped it.
func engineAgain(t *testing.T, dir string, env map[string]string) {
	t.Helper()
	launchdsEngine(t, dir, env)
}

// engineFleets is what the Engine of env's state folder owns, read through
// its door.
func engineFleets(t *testing.T, env map[string]string) []spec.EngineFleet {
	t.Helper()
	owned, err := engineclient.AtSocket(filepath.Join(env[clitest.VarState], "skein")).Fleets(t.Context())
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
	onlyLaunchd(t)
	dir, env, run := unkeptFleetMachine(t)
	engineBesideSkein(t, env)
	env["SKEIN_FAKE_LAUNCHCTL_DIR"] = t.TempDir()
	root := filepath.Dir(env["SKEIN_FAKE_LAUNCHCTL_DIR"]) // every folder of this test's
	env[clitest.VarState] = testkit.ShortDir(t)           // the Engine records its socket there
	env[clitest.VarRun] = testkit.ShortDir(t)             // the Engine's socket is in it, held to a socket path's length
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env[clitest.VarData], "skein", "tidy", "agents", "builder-1"))
	if r := run("fleet", "init"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	stopEngine := launchdsEngine(t, dir, env)
	mt := filepath.Join(env[clitest.VarConfig], "skein", "machine.toml")
	was := readFile(mt)
	writeFile(t, mt, string(enginetest.Machine("cap = 0\n"))) // no room, so the start queues builder and the Engine below starts it
	handedOver(t, env, run)
	if c := calls(t, env); strings.Contains(c, "new-session") {
		t.Fatalf("builder-1 started with no room, so the Engine below has nothing to start:\n%s", c)
	}
	listed := engineFleets(t, env)
	stopEngine() // the plist's own Engine, below, owns the fleet again from the machine's database
	writeFile(t, mt, was)
	b, err := os.ReadFile(atLogin(t, env, run, 0))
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
	defer settle(t, c, root, &out, filepath.Join(env[clitest.VarState], "skein", "engine", "engine.log"))
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		// the session whole, its entry in the config home's list, so the
		// Engine's end cuts no fake tmux off mid-write in the test's folders
		if agents, _ := os.ReadFile(filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-agents.json")); strings.Contains(calls(t, env), "new-session") && strings.Contains(string(agents), `"sessionId"`) {
			return
		}
	}
	crash, _ := os.ReadFile(filepath.Join(env[clitest.VarState], "skein", "tidy", "watch.crash.log"))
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
	if all := said.String() + string(logged); !strings.Contains(all, "loop is ended") {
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

// A start hands its fleet to the Engine of the login unit when the unit's
// TMPDIR is not the shell's. With no runtime folder, the sockets folder is
// under TMPDIR: the Engine a command started from the shell recorded its
// socket under the shell's TMPDIR, and that record stays once it stops. The
// unit's Engine, run with another TMPDIR as launchd runs it, records its own,
// and the start finds it there and hands the fleet over.
//
// What it costs when this fails: a start waits out the Engine's
// whole start on the socket the shell's Engine left, and refuses the
// hand-over while the unit's Engine answers (e2e, on the v0.4.0 binary).
func TestAStartHandsOverToAnEngineWhoseTMPDIRIsNotTheShells(t *testing.T) {
	t.Parallel()
	onlyLaunchd(t)
	dir, env, run := unkeptFleetMachine(t)
	engineBesideSkein(t, env)
	env["SKEIN_FAKE_LAUNCHCTL_DIR"] = testkit.ShortDir(t)
	env[clitest.VarState] = testkit.ShortDir(t) // the socket's record is in it
	env[clitest.VarRun] = ""                    // none, as on macOS, so the socket's folder is under TMPDIR
	tempAt(t, env, testkit.ShortDir(t))         // the shell's, short enough for a socket's path
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "init"); r.Code != 0 {
		log, _ := os.ReadFile(filepath.Join(env[clitest.VarState], "skein", "engine", "engine.log"))
		t.Fatalf("setup: exit %d:\n%s\nthe Engine's log:\n%s", r.Code, r.Out(), log)
	}
	launchdsEngine(t, dir, env)() // a command's Engine, under the shell's TMPDIR, stopped: its record stays
	unit := maps.Clone(env)
	unitTemp := testkit.ShortDir(t) // launchd's
	tempAt(t, unit, unitTemp)
	launchdsEngine(t, dir, unit)
	handedOver(t, env, run)
	rec, err := os.ReadFile(door.RecordFile(filepath.Join(env[clitest.VarState], "skein")))
	if err != nil || !strings.Contains(string(rec), filepath.Base(unitTemp)) {
		t.Errorf("the socket's record %q (%v) does not name the unit's TMPDIR %s: the case did not move the socket", rec, err, unitTemp)
	}
	if owned := engineFleets(t, env); len(owned) != 1 || owned[0].Name != "tidy" {
		t.Errorf("the Engine owns %+v, want tidy handed over", owned)
	}
}
