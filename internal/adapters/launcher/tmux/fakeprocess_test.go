package tmux

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// runFake runs the stand-in for name with env, and returns its
// stdout.
func runFake(t *testing.T, name string, env []string, args ...string) string {
	t.Helper()
	p := standin.Place(t, t.TempDir(), name)
	c := exec.Command(p, args...) //nolint:gosec // the test's own fake
	c.Env = append(testkit.Clean(os.Environ()), env...)
	out, err := c.Output()
	if err != nil {
		t.Fatalf("%s %v: %v %s", name, args, err, out)
	}
	return string(out)
}

// listedPID is the pid the fake claude would print for the one session in
// home's fake-agents.json, 0 for none.
func listedPID(t *testing.T, home string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(home, "fake-agents.json")) //nolint:gosec // the test's own fixture
	if err != nil {
		t.Fatal(err)
	}
	var list []struct{ PID int }
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	if len(list) == 0 {
		return 0
	}
	return list[0].PID
}

// X-162: a session of the fake tmux that plays a claude session lists a
// process of its own, running while the session is open, not pid 1; closing
// it ends that process before the close returns, as a closed claude ends,
// so the first look finds it gone. Split from package launcher's test, whose
// superset half stays with the fake superset (#782).
//
// What it costs when this fails: every park in the acceptance suite waits
// out goneWithin's full 5 s for a process that never ends, or a fake
// session's process outlives the test that opened it.
func TestTheFakeSessionsProcessEndsWhenItIsClosed(t *testing.T) {
	const sid = "11111111-1111-4111-8111-111111111111"
	open := func(t *testing.T, pid int) {
		t.Helper()
		if pid <= 1 {
			t.Fatalf("the session lists pid %d, not a process of its own", pid)
		}
		if _, err := proc.Start(pid); err != nil {
			t.Fatalf("pid %d is not running while its session is open: %v", pid, err)
		}
	}
	gone := func(t *testing.T, pid int) {
		t.Helper()
		if _, err := proc.Start(pid); !errors.Is(err, proc.ErrGone) {
			t.Errorf("pid %d still runs once its session is closed: %v", pid, err)
		}
	}
	home := t.TempDir()
	env := []string{"SKEIN_FAKE_TMUX_DIR=" + t.TempDir()}
	runFake(t, "tmux", env, "new-session", "-d", "-s", "acme_builder", "-c", t.TempDir(), "-e", "CLAUDE_CONFIG_DIR="+home, "--", "claude", "--session-id", sid)
	pid := listedPID(t, home)
	open(t, pid)
	runFake(t, "tmux", env, "kill-session", "-t", "=acme_builder")
	gone(t, pid)
	if n := listedPID(t, home); n != 0 {
		t.Errorf("the closed session is still listed, pid %d", n)
	}
}
