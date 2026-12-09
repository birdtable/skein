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
// the Engine's plist written, the fake launchctl holding it loaded, and the
// fake tmux holding the session of every agent the up started. The Engine
// runs, as the unit launchd holds loaded would run it, which keeps the list
// down takes the fleet off.
func downMachine(t *testing.T) (map[string]string, func(args ...string) string, string) {
	t.Helper()
	dir, env, run := unkeptFleetMachine(t)
	engineBesideSkein(t, env)
	env["SKEIN_FAKE_LAUNCHCTL_DIR"] = t.TempDir()
	env["XDG_STATE_HOME"], env["XDG_RUNTIME_DIR"] = testkit.ShortDir(t), testkit.ShortDir(t) // the Engine's socket, held to a socket path's length
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	stopLoose := launchdsEngine(t, dir, env) // a command's: the first up reads the ledger through it
	for _, args := range [][]string{{"up", "--apply"}, {"up", "--apply", "--watch"}} {
		r := run
		if args[len(args)-1] == "--watch" {
			stopLoose()
			r = func(args ...string) clitest.Result {
				got, _ := upAsLaunchdRunsIt(t, dir, env, run, args...)
				return got
			}
		}
		if r := r(args...); r.Code != 0 {
			t.Fatalf("%v: exit %d:\n%s", args, r.Code, r.Out())
		}
	}
	plist := filepath.Join(clitest.Home(t), "Library", "LaunchAgents", "dev.skein.engine.plist")
	if _, err := os.Stat(plist); err != nil {
		t.Fatalf("no plist to take down: %v", err)
	}
	runOut := func(args ...string) string {
		r := run(args...)
		return strings.TrimSpace(strings.Join([]string{string(rune('0' + r.Code)), r.Out()}, "|"))
	}
	return env, runOut, plist
}

// A dry run of down says it would take the fleet off the Engine, says
// nothing of unloading it, and changes nothing: the plist stays,
// launchctl is not called to boot anything out, the folder the plists live
// in is as it was, and the Engine's list still names the fleet (R1).
//
// What it costs when this fails: a person who looks at down's plan loses
// the watch, and with it every restart after a reboot.
func TestADryDownLeavesTheWatchAndItsPlist(t *testing.T) {
	t.Parallel()
	if goruntime.GOOS != "darwin" {
		t.Skip("launchd is macOS's")
	}
	env, run, plist := downMachine(t)
	before := tree(t, filepath.Join(clitest.Home(t), "Library", "LaunchAgents"))
	if listed := engineFleets(t, env); len(listed) != 1 || listed[0].Name != "tidy" {
		t.Fatalf("up --apply --watch did not hand tidy to the Engine: %+v", listed)
	}
	out := strings.Join(strings.Fields(run("down")), " ")
	if strings.Contains(out, "unload") {
		t.Errorf("down's dry run would unload the Engine:\n%s", out)
	}
	for _, want := range []string{"would take tidy off the Engine", "dry run, nothing taken off", "down --apply"} {
		if !strings.Contains(out, want) {
			t.Errorf("down's dry run does not say %q:\n%s", want, out)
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

// down --apply takes the fleet off the Engine and leaves the Engine and its
// plist, with no fleet left too; a second one says nothing is handed or
// loaded and exits as clean, and neither touches an agent: the fake tmux is
// called no more than before the first (R3: stop --all stands the agents
// down).
//
// What it costs when this fails: down kills the agents it was only to
// leave running, with their work unsaved, or a second down fails a script.
func TestDownAppliedLeavesTheEngineAndStopsNoAgent(t *testing.T) {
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
	sessions := sessionCalls(t, env)
	if !strings.Contains(sessions, "new-session") {
		t.Fatalf("the up started no session, so there is nothing to leave running:\n%s", sessions)
	}

	out := run("down", "--apply")
	if !strings.HasPrefix(out, "0|") || !strings.Contains(out, "watch is down") {
		t.Errorf("down --apply: want exit 0 and the watch down:\n%s", out)
	}
	if _, err := os.Stat(plist); err != nil {
		t.Errorf("down --apply took the Engine's plist: %v", err)
	}
	b, _ := os.ReadFile(launchctl)
	if since := strings.TrimPrefix(string(b), string(loaded)); strings.Contains(since, "bootout") {
		t.Errorf("down --apply booted the Engine out:\n%s", since)
	}
	if after := sessionCalls(t, env); after != sessions {
		t.Errorf("down touched the agents' sessions:\nbefore:\n%s\nafter:\n%s", sessions, after)
	}

	again := run("down", "--apply")
	if !strings.HasPrefix(again, "0|") || !strings.Contains(strings.Join(strings.Fields(again), " "), "tidy is not handed to the Engine") {
		t.Errorf("a second down --apply: want exit 0 and that nothing is loaded:\n%s", again)
	}
	if after := sessionCalls(t, env); after != sessions {
		t.Errorf("a second down touched the agents' sessions:\n%s", after)
	}
}

// On Linux the Engine is a systemd user unit: with no fleet handed to it,
// down says so and exits 0 without
// touching anything.
//
// What it costs when this fails: a Linux box's down fails a script that
// runs it everywhere, or stops an agent.
func TestDownWithNoUnitOnLinuxSaysSo(t *testing.T) {
	t.Parallel()
	if goruntime.GOOS != "linux" { //nolint:forbidigo // systemd's user units are Linux's
		t.Skip("systemd's user units are Linux's; a Linux run holds this row") //nolint:forbidigo // as above
	}
	_, env, run := unkeptFleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	r := run("down", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "tidy is not handed to the Engine") {
		t.Errorf("down --apply off macOS: exit %d:\n%s", r.Code, r.Out())
	}
	if strings.Contains(calls(t, env), "kill-session") {
		t.Errorf("down stopped a session:\n%s", calls(t, env))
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
