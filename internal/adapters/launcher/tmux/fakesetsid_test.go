package tmux

import (
	"os"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/standin"
)

// The launcher's new-session starts broken out of the caller's job, as
// startServer runs it, so the session it plays outlives the process that
// started it, the way a real tmux server's pane outlives the client. The fake's
// session is a process of its own, begun detached (standin.begin), so once the
// new-session client has exited it is still running. Where a session has a
// process group to leave, exec_unix_test.go holds that it left the run's.
//
// What it costs when this fails: on skein fleet start --apply the session's process is
// ended with skein's own run, and the acceptance rows that stop the agent find
// it already dead (TestStopsBehavioursAreRows).
func TestNewSessionsPlayedSessionOutlivesItsClient(t *testing.T) {
	t.Parallel()
	const sid = "22222222-2222-4222-8222-222222222222"
	p := standin.Place(t, t.TempDir(), "tmux")
	home := t.TempDir()
	env := append(testkit.Clean(os.Environ()), "SKEIN_FAKE_TMUX_DIR="+t.TempDir())
	argv := []string{"tmux", "new-session", "-d", "-s", "acme_builder", "-c", t.TempDir(), "-e", "CLAUDE_CONFIG_DIR=" + home, "--", "claude", "--session-id", sid}

	tree, err := startBrokenAway(gp.Start, gp.Detached{Path: p, Args: argv[1:], Env: env, Breakaway: true, Priority: gp.PriorityReset})
	if err != nil {
		t.Fatalf("new-session: %v", err)
	}
	exited := make(chan error, 1)
	go func() {
		_, err := tree.Leader.Wait()
		exited <- err
	}()
	select {
	case err := <-exited:
		if err != nil {
			t.Fatalf("waiting for the new-session client: %v", err)
		}
	case <-time.After(time.Minute):
		_ = tree.Leader.Kill() // the test has failed; a client already gone is the end asked for
		<-exited
		t.Fatal("the new-session client had not exited after a minute")
	}
	pid := listedPID(t, home)
	if pid <= 1 {
		t.Fatalf("the session lists pid %d, not a process of its own", pid)
	}
	if _, err := gp.StartOf(pid); err != nil {
		t.Errorf("the session's process (pid %d) did not outlive the new-session client: %v", pid, err)
	}
	// End the session's process, as a kill-session would: it is not in the
	// test's tree, so the test's own end does not reap it.
	runFake(t, "tmux", env, "kill-session", "-t", "=acme_builder")
}
