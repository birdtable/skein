package acceptance

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// #138, through the binary: up --apply --watch on macOS writes the
// project's launchd agent and loads it through launchctl, here the fake,
// and returns 0; doctor no longer says the watch is not installed; down
// --apply boots it out and takes the plist away.
//
// What it costs when this fails: after a reboot no watch comes back, and
// nothing wakes or restarts an agent until a person starts one by hand.
func TestUpWatchHandsTheWatchToLaunchdAndDownTakesItBack(t *testing.T) {
	t.Parallel()
	if goruntime.GOOS != "darwin" {
		t.Skip("launchd is macOS's")
	}
	_, env, run := fleetMachine(t)
	env["SKEIN_FAKE_LAUNCHCTL_DIR"] = t.TempDir()
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	plist := filepath.Join(clitest.Home(t), "Library", "LaunchAgents", "dev.skein.tidy.plist")
	if r := run("doctor"); !strings.Contains(r.Out(), "dev.skein.tidy is not installed") {
		t.Errorf("doctor before: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("up", "--apply", "--watch"); r.Code != 0 || !strings.Contains(r.Out(), "runs under launchd") {
		t.Fatalf("up --apply --watch: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := os.Stat(plist); err != nil {
		t.Fatalf("no plist: %v", err)
	}
	if r := run("doctor"); strings.Contains(r.Out(), "dev.skein.tidy is not installed") {
		t.Errorf("doctor after: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("down", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "watch is down") {
		t.Fatalf("down --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := os.Stat(plist); err == nil {
		t.Error("down left the plist to load at login")
	}
	b, _ := os.ReadFile(filepath.Join(env["SKEIN_FAKE_LAUNCHCTL_DIR"], "calls.log"))
	if !strings.Contains(string(b), "bootstrap gui/") || !strings.Contains(string(b), "bootout gui/") {
		t.Errorf("launchctl calls:\n%s", b)
	}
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
// here the fake) hands its watch to launchd, and the watch, run as launchd
// runs it, with the plist's environment and nothing else, in the plist's
// folder, starts its agent through that tmux. The plist carried PATH, HOME
// and XDG_ only, and a WorkingDirectory of ".", so the watch saw none of
// the fleet's sessions and started nothing.
//
// What it costs when this fails: after a reboot the watch runs and its
// agents don't, on any fleet off tmux's default server.
func TestALaunchdWatchStartsAPrivateTmuxFleetsAgents(t *testing.T) {
	t.Parallel()
	if goruntime.GOOS != "darwin" {
		t.Skip("launchd is macOS's")
	}
	dir, env, run := fleetMachine(t)
	env["SKEIN_FAKE_LAUNCHCTL_DIR"] = t.TempDir()
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("up", "--apply", "--watch"); r.Code != 0 || !strings.Contains(r.Out(), "runs under launchd") {
		t.Fatalf("up --apply --watch: exit %d:\n%s", r.Code, r.Out())
	}
	b, err := os.ReadFile(filepath.Join(clitest.Home(t), "Library", "LaunchAgents", "dev.skein.tidy.plist"))
	if err != nil {
		t.Fatal(err)
	}
	plist := string(b)
	folder, _ := filepath.EvalSymlinks(dir)
	if wd := plistString(plist, "WorkingDirectory"); wd != folder {
		t.Errorf("WorkingDirectory %q, want the roster's folder %s", wd, folder)
	}
	carried := map[string]string{}
	for _, kv := range plistEnv(plist) {
		k, v, _ := strings.Cut(kv, "=")
		carried[k] = v
	}
	// Without SKEIN_TMUX the watch would run the machine's tmux: never in a test.
	for k, want := range map[string]string{"SKEIN_TMUX": env["SKEIN_TMUX"], "SKEIN_CLAUDE": clitest.Claude(t), "CLAUDE_CONFIG_DIR": env["CLAUDE_CONFIG_DIR"]} {
		if carried[k] != want {
			t.Fatalf("the plist carries %s=%q, the fleet started with %q:\n%s", k, carried[k], want, plist)
		}
	}

	args := regexp.MustCompile(`<string>([^<]*)</string>`).FindAllStringSubmatch(strings.SplitN(strings.SplitN(plist, "<key>ProgramArguments</key>", 2)[1], "</array>", 2)[0], -1)
	argv := make([]string, 0, len(args))
	for _, a := range args {
		argv = append(argv, a[1])
	}
	// launchd's own: the plist's environment, and its label; the fakes'
	// folders, which are the test's, not skein's
	c := exec.Command(clitest.Binary(t), argv[1:]...) //nolint:gosec,noctx // the plist's own line, stopped below
	c.Dir = plistString(plist, "WorkingDirectory")
	c.Env = append(plistEnv(plist), "XPC_SERVICE_NAME=dev.skein.tidy", "NO_COLOR=1",
		"SKEIN_FAKE_TMUX_DIR="+env["SKEIN_FAKE_TMUX_DIR"], "SKEIN_CSWAP_DIR="+filepath.Join(t.TempDir(), "no-switcher"))
	var out strings.Builder
	c.Stdout, c.Stderr = &out, &out
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Process.Signal(os.Interrupt); _ = c.Wait() }()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if strings.Contains(calls(t, env), "new-session") {
			return
		}
	}
	t.Errorf("the watch launchd runs started no agent:\n%s\n%s", out.String(), calls(t, env))
}

// #206: a login item outlives the shell that wrote it, so up --watch says
// which Claude config home its watch will run with, in its dry run and
// where --apply writes the plist: CLAUDE_CONFIG_DIR as this shell has it,
// or the default home, and then the plist carries no CLAUDE_CONFIG_DIR.
//
// What it costs when this fails: a shell on another config home writes a
// login item that runs the fleet's watch on it from then on, and nothing
// said so.
func TestUpWatchSaysWhichConfigHomeItsWatchRunsWith(t *testing.T) {
	t.Parallel()
	if goruntime.GOOS != "darwin" {
		t.Skip("launchd is macOS's")
	}
	_, env, run := fleetMachine(t)
	env["SKEIN_FAKE_LAUNCHCTL_DIR"] = t.TempDir()
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	plist := filepath.Join(clitest.Home(t), "Library", "LaunchAgents", "dev.skein.tidy.plist")
	home := "the watch runs with CLAUDE_CONFIG_DIR=" + env["CLAUDE_CONFIG_DIR"]
	if r := run("up", "--watch"); !strings.Contains(r.Out(), home) {
		t.Errorf("up --watch's dry run with CLAUDE_CONFIG_DIR set: exit %d, no %q:\n%s", r.Code, home, r.Out())
	}
	if r := run("up", "--apply", "--watch"); r.Code != 0 || !strings.Contains(r.Out(), home) {
		t.Fatalf("up --apply --watch with CLAUDE_CONFIG_DIR set: exit %d, want %q:\n%s", r.Code, home, r.Out())
	}
	if r := run("down", "--apply"); r.Code != 0 {
		t.Fatalf("down --apply: exit %d:\n%s", r.Code, r.Out())
	}

	env["CLAUDE_CONFIG_DIR"] = ""
	const def = "the watch runs with the default config home"
	if r := run("up", "--watch"); !strings.Contains(r.Out(), def) {
		t.Errorf("up --watch's dry run with CLAUDE_CONFIG_DIR unset: exit %d, no %q:\n%s", r.Code, def, r.Out())
	}
	if r := run("up", "--apply", "--watch"); r.Code != 0 || !strings.Contains(r.Out(), def) {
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
}
