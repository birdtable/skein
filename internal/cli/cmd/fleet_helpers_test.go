package cmd

// The fixtures the fleet, asleep, ended, alive and holder tests share: a
// project is a roster in a folder of its own on a fake launcher, and the
// helpers that read what the launcher and the ledger were asked.

import (
	"encoding/json"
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

	"github.com/birdtable/go-testkit"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// A project is a roster in a folder of its own, its agents' folders, and
// every home skein reads or writes under the test's temp folder, run on
// a fake launcher.
type project struct {
	file, home, claude string
	fake               *fakelauncher.Launcher
}

// placedLaunchctl is the launchctl stand-in newProject placed for the test.
var placedLaunchctl string //nolint:gochecknoglobals // the tests that use it are serial: newProject swaps it

// T-104, R1: plan and up without --apply start nothing, write nothing and
// log nothing, the plan they print is a golden, plan ends failed on drift and

// js is s as a JSON string, for a fixture a path goes into: a \ in a path
// is an escape in JSON, as it is in TOML's double quotes.
func js(s string) string {
	b, err := json.Marshal(s) //nolint:forbidigo // a fixture's JSON string, not a command's output
	if err != nil {
		return `""`
	}
	return string(b)
}

// slashed is out with each spelling of the path p, a \ in it escaped or a /
// or as it is, made name, and what follows it in the path written with /: a
// golden holds one form of a path. A p with no \ in it is only replaced.
func slashed(out, p, name string) string {
	if !strings.Contains(p, `\`) {
		return strings.ReplaceAll(out, p, name)
	}
	for _, form := range []string{strings.Trim(js(p), `"`), p, filepath.ToSlash(p)} {
		rest := regexp.MustCompile(regexp.QuoteMeta(form) + `((?:[\\/]{1,2}[\w.-]+)*)`)
		out = rest.ReplaceAllStringFunc(out, func(m string) string {
			return name + strings.ReplaceAll(strings.ReplaceAll(m[len(form):], `\\`, "/"), `\`, "/")
		})
	}
	return out
}

func newProject(t testing.TB, roster string) *project {
	t.Helper()
	// a test run from inside a Claude session is not the caller of stop --all
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	dir := t.TempDir()
	p := &project{file: filepath.Join(dir, "skein.toml"), home: filepath.Join(dir, "home"), claude: t.TempDir(), fake: fakelauncher.New()}
	if !strings.Contains(roster, "home =") {
		roster = strings.Replace(roster, "skein = \"0.1\"\n", "skein = \"0.1\"\nhome = '"+p.home+"'\n", 1)
	}
	if err := os.WriteFile(p.file, []byte(roster), 0o600); err != nil {
		t.Fatal(err)
	}
	// LOCALAPPDATA is where skein's folders are in no XDG layout (Windows)
	for _, k := range []string{"XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "LOCALAPPDATA"} {
		t.Setenv(k, t.TempDir())
	}
	t.Setenv("CLAUDE_CONFIG_DIR", p.claude)
	trustHome(t, p.claude, dir, p.home)
	t.Setenv("SKEIN_AGENT", "")
	// a session the tests read is this process (alive): a park does not wait for it
	swap(t, &goneWithin, 0)
	swap(t, &deliveredWithin, 0)
	t.Setenv("SKEIN_PROJECT", "")
	// launchd only ever the fake, loading nothing, into a folder of the
	// test's own
	fake := standin.Place(t, t.TempDir(), "launchctl")
	t.Setenv("SKEIN_LAUNCHCTL", fake)
	swap(t, &placedLaunchctl, fake)
	t.Setenv("SKEIN_FAKE_LAUNCHCTL_DIR", t.TempDir())
	// systemd only ever the fake, holding no unit
	t.Setenv("SKEIN_SYSTEMCTL", standin.Place(t, isolate.TempDir(t), "systemctl"))
	t.Setenv("SKEIN_FAKE_SYSTEMCTL_DIR", t.TempDir())
	t.Setenv("XPC_SERVICE_NAME", "")
	swap(t, &launcherFor, func(string, spec.LauncherOptions) (spec.Launcher, error) { return p.fake, nil })
	swap(t, &statusPoll, 5*time.Millisecond)
	swap(t, &stopPoll, 5*time.Millisecond)
	// every agent's folder is there unless a test says otherwise
	swap(t, &folderReads, lifecycle.Reads(&there{}))
	return p
}

// trustHome has the Claude home claude trust the project's home folder, by
// its path and by dir's real one, as a start's own write leaves it: every
// agent's folder under it is trusted unless a test writes its own
// .claude.json, so a test of something else reads no trust dialog. Claude
// writes a folder's key with / on every system.
func trustHome(t testing.TB, claude, dir, home string) {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	b := fmt.Sprintf(`{"projects":{%q:{"hasTrustDialogAccepted":true},%q:{"hasTrustDialogAccepted":true}}}`, filepath.ToSlash(home), filepath.ToSlash(filepath.Join(resolved, "home")))
	if err := os.WriteFile(filepath.Join(claude, ".claude.json"), []byte(b), 0o600); err != nil {
		t.Fatal(err)
	}
}

// worktree makes agent's folder a git clone whose branch is pushed: a copy
// of the test process's one pushed pair, so it runs no git.
func (p *project) worktree(t testing.TB, agent string) string {
	t.Helper()
	dir := filepath.Join(p.home, "agents", agent)
	clitest.Pushed(t, dir)
	return dir
}

// git runs git with args in dir, a test's own repository, and answers what
// it printed, trimmed.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	c := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // git, with a test's own arguments, in its own repository
	c.Env = testkit.Clean(os.Environ())
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// alive is the pid of a process that runs as long as the test does, its own:
// pid 1 never ends either, but Windows has none.
func alive() int { return os.Getpid() }

// session is Claude's list saying agent's session sid is idle (or status)
// in its folder, as the fake claude prints it: the ids in name order.
func (p *project) session(t *testing.T, sessions map[string]string) {
	t.Helper()
	var list []map[string]any
	for _, agent := range slices.Sorted(maps.Keys(sessions)) {
		status := sessions[agent]
		list = append(list, map[string]any{"sessionId": "11111111-1111-4111-8111-11111111111" + fmt.Sprint(len(list)), "pid": alive(),
			"cwd": filepath.Join(p.home, "agents", agent), "name": agent, "kind": "interactive", "status": status, "startedAt": 1792500000000})
	}
	b, _ := json.Marshal(list) //nolint:forbidigo // the fake claude's list, a fixture file, not a command's output
	if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (p *project) starts() []string {
	var out []string
	for _, c := range p.fake.Calls {
		if a, ok := strings.CutPrefix(c, "start "); ok {
			out = append(out, a)
		}
	}
	return out
}

func lines(t *testing.T) []string {
	t.Helper()
	ls, _, err := ledger.Read(envDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range ls {
		out = append(out, l.Action+" "+l.Agent+": "+l.Reason)
	}
	return out
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func (p *project) closes() int {
	n := 0
	for _, c := range p.fake.Calls {
		if strings.HasPrefix(c, "close") {
			n++
		}
	}
	return n
}
