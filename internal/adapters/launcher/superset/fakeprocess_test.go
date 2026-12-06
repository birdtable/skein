package superset

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// X-162: a terminal of the fake superset that plays a claude session lists
// a process of its own, running while the
// session is open, not pid 1; closing it ends that process before the close
// returns, as a closed claude ends, so the first look finds it gone.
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

	t.Run("superset", func(t *testing.T) {
		home := t.TempDir()
		env := []string{"SKEIN_FAKE_SUPERSET_DIR=" + t.TempDir(), "CLAUDE_CONFIG_DIR=" + home}
		out := runFake(t, "superset", env, "workspaces", "create", "--local", "--project", "p", "--name", "acme-builder", "--tag", "skein:acme", "--checkout", "local", "--json")
		var ws struct{ Workspace struct{ ID string } }
		if err := json.Unmarshal([]byte(out), &ws); err != nil || ws.Workspace.ID == "" {
			t.Fatalf("%v: %s", err, out)
		}
		line := "claude --session-id " + sid
		for i, shut := range [][]string{
			{"terminals", "close", "--local", "--workspace", ws.Workspace.ID, "--terminal"},
			{"workspaces", "archive", ws.Workspace.ID, "--local", "--json"},
		} {
			out := runFake(t, "superset", env, "terminals", "create", "--local", "--workspace", ws.Workspace.ID, "--cwd", t.TempDir(), "--command", line)
			var term struct{ TerminalID string }
			if err := json.Unmarshal([]byte(out), &term); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			pid := listedPID(t, home)
			open(t, pid)
			if i == 0 {
				shut = append(shut, term.TerminalID)
			}
			runFake(t, "superset", env, shut...)
			if t.Run(strings.Join(shut[:2], " "), func(t *testing.T) { gone(t, pid) }); listedPID(t, home) != 0 {
				t.Errorf("%v: the closed terminal is still listed", shut[:2])
			}
		}
	})
}
