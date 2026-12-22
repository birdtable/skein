package hook

import (
	"io"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// standInWord is the argument that makes TestTheStandInSession the process
// a session is in these tests.
const standInWord = "stand-in-session"

// TestTheStandInSession is no test of its own: run with standInWord, it is a
// process that lives until its stdin ends.
func TestTheStandInSession(t *testing.T) {
	t.Parallel()
	if !slices.Contains(os.Args, standInWord) {
		return
	}
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		t.Error(err)
	}
}

// standInSession starts a process to stand for a session's, and is its pid
// and what ends it.
func standInSession(t *testing.T) (pid int, end func()) {
	t.Helper()
	c := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestTheStandInSession$", standInWord) //nolint:gosec // the test binary itself
	in, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	return c.Process.Pid, func() {
		if err := in.Close(); err != nil {
			t.Error(err)
		}
		if err := c.Wait(); err != nil {
			t.Error(err)
		}
	}
}

// The wait at a stop ends with the session's own process, whichever program
// ran the hook: its parent, the small hook program, lives on here as it does
// while it waits for skein, and a note that comes after the session ended is
// left held for the agent's next session.
//
// What it costs when this fails: a session closed at its prompt leaves its
// wait running for up to a day, which takes the agent's next note and gives
// it to no one.
//
//nolint:paralleltest // serial: newFixture sets the environment
func TestTheWaitEndsWithTheSessionNotItsParent(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	x.d.Watchers = watchers(x.d.Dirs, x.d.Says, func(spec.Event, map[string]any) {})
	pid, end := standInSession(t)
	x.d.Env.PID = pid
	looks := 0
	x.d.Wait = WaitClock{Poll: time.Millisecond, Limit: time.Minute, Sleep: func(time.Duration) {
		if looks++; looks == 3 {
			end()
			if err := inbox.Post(t.Context(), x.d.Dirs, "acme", "builder-2", inbox.Note{ID: "send-1", At: at, From: "hub", Text: "take #12"}); err != nil {
				t.Error(err)
			}
		}
	}}
	if code := x.run(EvStop, WaitAtStop, `{"session_id": "s-1"}`); code != 0 || x.err.Len() != 0 {
		t.Errorf("the wait outlived its session: exit %d, %q", code, x.err.String())
	}
	if looks != 3 {
		t.Errorf("it ended after %d looks, want at the first past its session's end, 3", looks)
	}
	if n, err := inbox.Pending(x.d.Dirs, "acme", "builder-2"); n != 1 || err != nil {
		t.Errorf("%d note(s) held after the session ended, %v; want the one, for the next session", n, err)
	}
}
