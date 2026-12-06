package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/plan"
)

const capOneRoster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 1

[[agent]]
name     = "builder"
role     = "builder"
repo     = "me/acme"
worktree = "builder"

[[agent]]
name     = "tester"
role     = "builder"
repo     = "me/acme"
worktree = "tester"
`

// #3862: while another command holds the round lock, as a watch's round
// at the machine cap does past a minute, a send to a queued agent holds the
// note and answers within 2 s, and a park of an idle agent answers within
// 10 s, each naming the holder. Neither waits the round out. The bounds are
// the real ones: nothing here shortens them.
//
// What it costs when this fails: every send and park on a full machine
// blocks for minutes, and the leads who send them stall with it.
func TestSendAndParkAnswerInTimeUnderAHeldRoundLock(t *testing.T) { //nolint:paralleltest // serial: it swaps con.DryRun() and holds the project's round lock
	p := newProject(t, capOneRoster)
	p.worktree(t, "builder")
	p.worktree(t, "tester")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); len(p.starts()) != 1 {
		t.Fatalf("up at cap 1: exit %d starts %v\n%s", code, p.starts(), out)
	}
	p.session(t, map[string]string{"builder": "idle"})
	noGates(t)
	path, err := projectFile(envDirs(t), "acme", "round.lock")
	if err != nil {
		t.Fatal(err)
	}
	held, err := plan.LockRound(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()

	var out string
	var code int
	within := func(d time.Duration, what string, run func() int) {
		t.Helper()
		done := make(chan struct{})
		go func() {
			out, code = capture(t, run)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(d):
			t.Fatalf("%s did not answer within %s of a held round lock", what, d)
		}
	}
	within(2*time.Second, "the send to the queued tester", func() int {
		return Send(SendOptions{File: p.file, Name: "tester", Text: "run the final check"})
	})
	if flat := strings.Join(strings.Fields(out), " "); code != ending.Code(ending.Refused) || !strings.Contains(flat, "queued, not delivered") || !strings.Contains(flat, "posted to tester's inbox") {
		t.Errorf("send to the queued tester: exit %d, want refused, the note posted and queued:\n%s", code, out)
	}
	within(10*time.Second, "the park of the idle builder", func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) })
	if code != ending.Code(ending.Busy) || !strings.Contains(strings.Join(strings.Fields(out), " "), "builder is not parked, and is left as it was") || p.closes() != 0 {
		t.Errorf("park: exit %d closes %d\n%s", code, p.closes(), out)
	}
}
