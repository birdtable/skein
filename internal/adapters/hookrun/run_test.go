package hookrun

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/standin"
)

// slowhook is the test hook, built once for the package's tests.
var slowhook string //nolint:gochecknoglobals // tests.isolation: built once in TestMain, read only after

func TestMain(m *testing.M) {
	code, err := testkit.Main(tests(func() int {
		if code := build(); code != 0 {
			return code
		}
		return m.Run()
	}), testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// tests is the package's own setup and then its tests, run inside Main's
// isolation as m.Run is: what it sets in the environment is the tests'.
type tests func() int

// Run runs them.
func (f tests) Run() int { return f() }

// build builds testdata/slowhook into a folder of its own, slowhook its
// path, and is 0 or the code TestMain exits with. go names the program in
// the folder, so it is one the system starts: slowhook, or slowhook.exe.
func build() int {
	dir, err := os.MkdirTemp("", "slowhook")
	if err != nil {
		return 1
	}
	c := exec.Command("go", "build", "-o", dir+string(filepath.Separator), "./testdata/slowhook") //nolint:gosec,noctx // go, with a path made here; go test -timeout holds the deadline
	c.Env = testkit.Clean(os.Environ())
	if out, err := c.CombinedOutput(); err != nil {
		os.Stderr.Write(append(out, '\n')) //nolint:forbidigo // cli.errors.3: TestMain has no writer; the build's own words, before the exit
		return 1
	}
	built, err := os.ReadDir(dir)
	if err != nil || len(built) != 1 {
		return 1
	}
	slowhook = filepath.Join(dir, built[0].Name())
	return 0
}

// A hook that runs past its timeout is stopped with the child it
// started, and neither is alive afterwards.
//
// What it costs when this fails: a team hook that forks leaves a process on
// the machine for every guarded action, and holds what it held.
func TestATimedOutHookLeavesNoProcess(t *testing.T) {
	t.Parallel()
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	h := Hook{Name: "forks", Path: slowhook, Args: []string{"fork", pidFile}, Timeout: 2 * time.Second}
	got := Run(t.Context(), h, t.TempDir(), []byte(`{"event":"PreToolUse"}`))
	if got.Outcome != Unread || !strings.Contains(got.Reason, "timeout") {
		t.Errorf("a timed-out hook: %+v, want unread naming its timeout", got)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("the hook wrote no child's pid: %v", err)
	}
	pid, err := strconv.Atoi(string(b))
	if err != nil {
		t.Fatal(err)
	}
	child := standin.Note(pid)
	if alive := waitGone(pid, 5*time.Second); alive {
		_ = child.Signal(os.Kill) // the test's own leftover, ended so the run leaves none
		t.Errorf("the hook's child %d outlived the hook", pid)
	}
}

// waitGone is whether pid is still a process after within: a tree's kill
// ends its members, and the system reaps them a moment after.
func waitGone(pid int, within time.Duration) bool {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	end := time.After(within)
	for {
		if _, err := proc.StartOf(pid); errors.Is(err, proc.ErrNoProcess) {
			return false
		}
		select {
		case <-end:
			return true
		case <-tick.C:
		}
	}
}

// Exit 0 allows, exit 2 denies with the hook's stdout as the
// reason, and every other end is unread with its cause, never a panic.
//
// What it costs when this fails: a hook that crashes or floods reads as an
// allow, and the guard waves through what the team meant to stop.
func TestHookResults(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		hook   Hook
		want   Outcome
		reason string
	}{
		{"exit 0", Hook{Path: slowhook, Args: []string{"exit", "0", ""}}, Allow, ""},
		{"exit 2", Hook{Path: slowhook, Args: []string{"exit", "2", "no pushes to main\n"}}, Deny, "no pushes to main"},
		{"exit 1", Hook{Path: slowhook, Args: []string{"exit", "1", "broke"}}, Unread, "exited 1"},
		{"missing", Hook{Path: filepath.Join(t.TempDir(), "gone"+filepath.Ext(slowhook))}, Unread, "gone"}, // named as a program is here, so what is refused is that it is missing
		{"flood", Hook{Path: slowhook, Args: []string{"flood"}}, Unread, "output cap"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.hook.Name, c.hook.Timeout = c.name, 10*time.Second
			got := Run(t.Context(), c.hook, t.TempDir(), nil)
			if got.Outcome != c.want || !strings.Contains(got.Reason, c.reason) {
				t.Errorf("%s: %+v, want %s with %q", c.name, got, c.want, c.reason)
			}
		})
	}
}

// A hook sees only the environment the adapter names: a variable of
// the test's own does not reach it.
//
// What it costs when this fails: a hook a team wrote reads skein's and the
// operator's variables, a token among them.
func TestAHookGetsABareEnvironment(t *testing.T) {
	t.Setenv("SKEIN_HOOKRUN_LEAK", "secret")
	h := Hook{Name: "env", Path: slowhook, Args: []string{"env"}, Env: []string{"TEAM=acme"}, Timeout: 10 * time.Second}
	got := Run(t.Context(), h, t.TempDir(), nil)
	if got.Outcome != Deny {
		t.Fatalf("the env hook: %+v", got)
	}
	if strings.Contains(got.Reason, "SKEIN_HOOKRUN_LEAK") {
		t.Errorf("a variable of the test's own reached the hook:\n%s", got.Reason)
	}
	if !strings.Contains(got.Reason, "TEAM=acme") {
		t.Errorf("the hook's own variable did not reach it:\n%s", got.Reason)
	}
}
