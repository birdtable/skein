package acceptance

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// downMachine is a tidy fleet up and handed to the Engine under launchd:
// start at login on, the fake launchctl holding its unit loaded, and the
// fake tmux holding the session of every agent the up started. The Engine
// runs, as the unit launchd holds loaded would run it, which keeps the list
// fleet stop takes the fleet off.
func downMachine(t *testing.T) (map[string]string, func(args ...string) string, string) {
	t.Helper()
	dir, env, run := unkeptFleetMachine(t)
	engineBesideSkein(t, env)
	env["SKEIN_FAKE_LAUNCHCTL_DIR"] = t.TempDir()
	env["XDG_STATE_HOME"], env["XDG_RUNTIME_DIR"] = testkit.ShortDir(t), testkit.ShortDir(t) // the Engine's socket, held to a socket path's length
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder-1"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	launchdsEngine(t, dir, env)
	if r := run("fleet", "start", "--apply"); r.Code != 0 {
		t.Fatalf("fleet start: exit %d:\n%s", r.Code, r.Out())
	}
	plist := atLogin(t, env, run, os.Getpid())
	runOut := func(args ...string) string {
		r := run(args...)
		return strings.TrimSpace(strings.Join([]string{string(rune('0' + r.Code)), r.Out()}, "|"))
	}
	return env, runOut, plist
}

// A dry run of fleet stop says it would end the Engine's rounds of the fleet,
// says nothing of unloading the Engine, and changes nothing: the plist stays,
// launchctl is not called to boot anything out, the folder the plists live
// in is as it was, and the Engine's list still names the fleet (R1).
//
// What it costs when this fails: a person who looks at the stop's plan loses
// the watch, and with it every restart after a reboot.
func TestADryFleetStopLeavesTheEngineItsFleet(t *testing.T) {
	t.Parallel()
	if goruntime.GOOS != "darwin" {
		t.Skip("launchd is macOS's")
	}
	env, run, plist := downMachine(t)
	before := tree(t, filepath.Join(clitest.Home(t), "Library", "LaunchAgents"))
	if listed := engineFleets(t, env); len(listed) != 1 || listed[0].Name != "tidy" {
		t.Fatalf("fleet start did not hand tidy to the Engine: %+v", listed)
	}
	out := strings.Join(strings.Fields(run("fleet", "stop", "--dry-run")), " ")
	if strings.Contains(out, "unload") {
		t.Errorf("fleet stop's dry run would unload the Engine:\n%s", out)
	}
	for _, want := range []string{"would end the Engine's rounds of tidy", "dry run, nothing asked"} {
		if !strings.Contains(out, want) {
			t.Errorf("fleet stop's dry run does not say %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(plist); err != nil {
		t.Errorf("a dry run took the plist: %v", err)
	}
	for p, sum := range tree(t, filepath.Join(clitest.Home(t), "Library", "LaunchAgents")) {
		if before[p] != sum {
			t.Errorf("a dry run changed %s", p)
		}
	}
	if len(tree(t, filepath.Join(clitest.Home(t), "Library", "LaunchAgents"))) != len(before) {
		t.Errorf("a dry run changed which files the plist folder holds")
	}
	if b, _ := os.ReadFile(filepath.Join(env["SKEIN_FAKE_LAUNCHCTL_DIR"], "calls.log")); strings.Contains(string(b), "bootout") {
		t.Errorf("a dry run booted the watch out:\n%s", b)
	}
	if after := engineFleets(t, env); len(after) != 1 || after[0].Name != "tidy" {
		t.Errorf("a dry run changed the Engine's list: %+v", after)
	}
}

// fleet stop --apply stands the agents down and leaves the Engine and its
// plist: one whose stand-down no hook answers is left running, refused, and
// the Engine goes on with its fleet. A second one, its hooks answering,
// closes it clean, and the Engine lets the fleet go.
//
// What it costs when this fails: a stop boots out the Engine other fleets
// run on, closes a session whose work it never read, or leaves the fleet on
// the Engine, which starts it again.
func TestAFleetStopLeavesTheEngineAndASessionItCannotSettle(t *testing.T) {
	t.Parallel()
	if goruntime.GOOS != "darwin" {
		t.Skip("launchd is macOS's")
	}
	env, run, plist := downMachine(t)
	launchctl := filepath.Join(env["SKEIN_FAKE_LAUNCHCTL_DIR"], "calls.log")
	loaded, err := os.ReadFile(launchctl)
	if err != nil {
		t.Fatal(err)
	}
	if sessions := sessionCalls(t, env); !strings.Contains(sessions, "new-session") {
		t.Fatalf("the start started no session, so there is nothing to stand down:\n%s", sessions)
	}

	out := run("fleet", "stop", "--apply", "--wait", "1s")
	if !strings.HasPrefix(out, "5|") || !strings.Contains(out, "0 stood down clean, 1 refused") {
		t.Errorf("fleet stop --apply with no hook: want refused:\n%s", out)
	}
	if owned := engineFleets(t, env); len(owned) != 1 || owned[0].Name != "tidy" {
		t.Errorf("a stop that left builder-1 up took tidy off the Engine's list: %+v", owned)
	}
	if after := sessionCalls(t, env); strings.Contains(after, "kill-session") {
		t.Errorf("fleet stop closed a session that never settled:\n%s", after)
	}

	done := clitest.ClaudeHooks(t, env, "tidy")
	again := run("fleet", "stop", "--apply", "--wait", "20s")
	done()
	if !strings.HasPrefix(again, "0|") || !strings.Contains(again, "1 stood down clean, 0 refused") {
		t.Errorf("a second fleet stop --apply, its hooks answering: want exit 0 and builder-1 closed:\n%s", again)
	}
	if owned := engineFleets(t, env); len(owned) != 0 {
		t.Errorf("fleet stop left tidy on the Engine's list: %+v", owned)
	}
	if _, err := os.Stat(plist); err != nil {
		t.Errorf("fleet stop --apply took the Engine's plist: %v", err)
	}
	b, _ := os.ReadFile(launchctl)
	if since := strings.TrimPrefix(string(b), string(loaded)); strings.Contains(since, "bootout") {
		t.Errorf("fleet stop --apply booted the Engine out:\n%s", since)
	}
}

// A fleet the Engine does not keep and whose agents do not run is stopped
// with nothing to do: exit 0, on every system.
//
// What it costs when this fails: a script that stops a fleet everywhere
// fails on the machine where it was never started.
func TestAFleetStopWithNothingRunningIsDone(t *testing.T) {
	t.Parallel()
	_, env, run := unkeptFleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	r := run("fleet", "stop", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "not running") {
		t.Errorf("fleet stop --apply with nothing running: exit %d:\n%s", r.Code, r.Out())
	}
	if strings.Contains(calls(t, env), "kill-session") {
		t.Errorf("it closed a session:\n%s", calls(t, env))
	}
}

// sessionCalls is every call to the fake tmux that starts, ends or types
// into a session, one a line: the Engine's worker reads the sessions as it
// runs its rounds, which touches none.
func sessionCalls(t *testing.T, env map[string]string) string {
	t.Helper()
	var touched []string
	for l := range strings.SplitSeq(calls(t, env), "\n") {
		for _, verb := range []string{"new-session", "kill-session", "kill-server", "send-keys", "kill-pane"} {
			if strings.Contains(l, verb) {
				touched = append(touched, l)
				break
			}
		}
	}
	return strings.Join(touched, "\n")
}
