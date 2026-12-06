package tmux

import (
	"os"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/standin"
)

// #4012: the fake tmux's new-session returns only once the session's
// process has left the run's process group, as a real tmux server's pane
// is never in skein's. It runs through go-proc's Run, as clitest runs
// skein, whose Left says whether the run's group still held a process
// when the fake exited.
//
// What it costs when this fails: on a loaded box skein up --apply exits
// before the fake session's process has left its group, go-proc ends that
// process as one left running, and the acceptance rows that stop the agent
// find it dead (TestStopsBehavioursAreRows).
func TestTheFakeSessionsProcessHasLeftTheRunsGroupWhenNewSessionReturns(t *testing.T) {
	t.Parallel()
	const sid = "22222222-2222-4222-8222-222222222222"
	p := standin.Place(t, t.TempDir(), "tmux")
	home := t.TempDir()
	r, err := gp.Run(t.Context(), gp.Cmd{
		Path: p, Args: []string{"new-session", "-d", "-s", "acme_builder", "-c", t.TempDir(), "-e", "CLAUDE_CONFIG_DIR=" + home, "--", "claude", "--session-id", sid},
		Env:     append(testkit.Clean(os.Environ()), "SKEIN_FAKE_TMUX_DIR="+t.TempDir()),
		Timeout: time.Minute, MaxOutput: 64 << 10,
	})
	if err != nil || r.Code != 0 {
		t.Fatalf("new-session: exit %d, %v: %s%s", r.Code, err, r.Stdout, r.Stderr)
	}
	if pid := listedPID(t, home); pid <= 1 {
		t.Fatalf("the session lists pid %d, not a process of its own", pid)
	}
	if r.Left {
		t.Errorf("new-session returned with the session's process still in the run's group: %+v", r.Held)
	}
}
