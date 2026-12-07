package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// #3487: send --apply posts its note and returns, even while another
// command holds the project's round lock: a watch's round that stands a
// busy agent down, or a stop waiting on one, holds it for minutes. The
// note is in the inbox, and send says the round is under way rather than
// waiting it out.
//
// What it costs when this fails: every note a hub or a lead sends to a
// busy fleet costs its turn two minutes, and an unattended agent's tool
// call runs into its own timeout.
func TestSendReturnsWhileAnotherRoundHoldsTheLock(t *testing.T) {
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || len(p.starts()) != 1 {
		t.Fatalf("up: exit %d starts %v\n%s", code, p.starts(), out)
	}
	p.session(t, map[string]string{"builder": "busy"})
	noGates(t)
	path, err := projectFile(envDirs(t), "acme", "round.lock")
	if err != nil {
		t.Fatal(err)
	}
	held, err := plan.LockRound(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	released := false
	release := func() {
		if !released {
			released = true
			_ = held.Release()
		}
	}
	defer release()

	type result struct {
		out  string
		code int
	}
	done := make(chan result, 1)
	go func() {
		out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Text: "review PR 41"}) })
		done <- result{out, code}
	}()
	var r result
	select {
	case r = <-done:
	case <-time.After(20 * time.Second):
		release() // let the send end, so the test does not leave it blocked
		r = <-done
		t.Fatalf("send --apply had not returned 20s after posting, with the round lock held:\n%s", r.out)
	}
	if r.code != ending.Code(ending.Refused) || !strings.Contains(r.out, "posted to builder's inbox") || !strings.Contains(r.out, "round lock") {
		t.Errorf("exit %d, want 75, posted, and the round named:\n%s", r.code, r.out)
	}
	if n, err := inbox.Pending(envDirs(t), "acme", "builder"); err != nil || n != 1 {
		t.Errorf("the inbox holds %d notes (%v), want the one posted", n, err)
	}
}

// #3579: a note posted while another command held the round lock, which on a
// loaded machine is a watch's round planning for minutes, reaches a running
// idle agent in the watch's next round: the round nudges its hook, with no
// lock taken for it.
//
// What it costs when this fails: a hub's note to an idle agent sits in its
// inbox for as long as the machine is loaded, and the agent never reads it.
func TestAWatchRoundDeliversANoteSendLeftWhileTheLockWasHeld(t *testing.T) {
	t.Cleanup(inbox.Register()) // the build wires the inbox in cmd/skein; a test wires its own
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || len(p.starts()) != 1 {
		t.Fatalf("up: exit %d starts %v\n%s", code, p.starts(), out)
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
	out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Text: "review PR 41"}) })
	_ = held.Release()
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "round lock") {
		t.Fatalf("send with the lock held: exit %d, want 75 and the round named:\n%s", code, out)
	}
	inboxFile, err := inbox.Path(envDirs(t), "acme", "builder")
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(inboxFile)

	fl, ec := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(ec)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() {
		var c int
		capture(t, func() int { c = watchFleet(ctx, fl); return 0 })
		done <- c
	}()
	nudged := false
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if now, _ := os.ReadFile(inboxFile); len(now) > len(before) {
			nudged = true
			break
		}
	}
	cancel()
	<-done
	if !nudged {
		t.Errorf("the watch's round did not nudge builder's inbox for the note send left")
	}
}

// #3597, #3587: send and release, while another command holds the round
// lock, end on "queued, not delivered", never "done", refused, and name the
// holder: its command and pid, and what delivers the note.
//
// What it costs when this fails: a lead reads "done", moves on, and a
// release-blocking note waits in an idle agent's inbox; a caller that
// loops on release has no exit code to loop on.
func TestSendAndReleaseUnderAHeldRoundSayQueuedNotDone(t *testing.T) { //nolint:paralleltest // serial: it swaps con.DryRun(), and holds the project's round lock and lists it on the Engine
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || len(p.starts()) != 1 {
		t.Fatalf("up: exit %d starts %v\n%s", code, p.starts(), out)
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
	pid := fmt.Sprintf("pid %d", os.Getpid())
	for name, run := range map[string]func() int{
		"send":    func() int { return Send(SendOptions{File: p.file, Name: "builder", Text: "run the final check"}) },
		"release": func() int { return Release(ReleaseOptions{File: p.file, Name: "builder"}) },
	} {
		out, code := capture(t, run)
		flat := strings.Join(strings.Fields(out), " ")
		if code != ending.Code(ending.Refused) || !strings.Contains(flat, "queued, not delivered") || !strings.Contains(flat, pid) ||
			!strings.Contains(flat, "No watch runs") || !strings.Contains(flat, "skein release builder --apply") {
			t.Errorf("%s: exit %d, want 75, queued, the holder's %s, and the line to run again:\n%s", name, code, pid, out)
		}
		if strings.Contains(out, "done") {
			t.Errorf("%s said done while the note only waits:\n%s", name, out)
		}
	}
	list, err := fleets(envDirs(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := list.Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, p.file)}); err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int { return Release(ReleaseOptions{File: p.file, Name: "builder"}) })
	if want := "The watch delivers it in its next round"; code != ending.Code(ending.Refused) || !strings.Contains(strings.Join(strings.Fields(out), " "), want) {
		t.Errorf("with the fleet on the Engine: exit %d, want 75 and %q:\n%s", code, want, out)
	}
}

// #3587: a command that waits for the round lock says so at once, with who
// holds it, and takes the lock once it is let go.
//
// What it costs when this fails: park waits out a watch's round printing
// nothing, and a caller with a timeout reads an empty run as a park that
// took.
func TestAWaitForTheRoundLockIsSaidAtOnce(t *testing.T) { //nolint:paralleltest // serial: it holds the project's round lock and takes os.Stdout and os.Stderr
	newProject(t, parkRoster)
	path, err := projectFile(envDirs(t), "acme", "round.lock")
	if err != nil {
		t.Fatal(err)
	}
	held, err := plan.LockRound(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	// The holder lets go once the waiter has said it waits, and not before:
	// the words come while the lock is still held.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	said := make(chan string, 1)
	go func() {
		var b strings.Builder
		buf := make([]byte, 4096)
		released := false
		for {
			n, err := r.Read(buf)
			b.Write(buf[:n])
			if !released && strings.Contains(b.String(), "waiting for") {
				released = true
				_ = held.Release()
			}
			if err != nil {
				break
			}
		}
		_ = r.Close()
		said <- b.String()
	}()
	so, se := os.Stdout, os.Stderr //nolint:forbidigo // the test reads what oneRound prints, as capture does
	os.Stdout, os.Stderr = w, w    //nolint:forbidigo // as above
	l := oneRound(t.Context(), envDirs(t), "acme")
	os.Stdout, os.Stderr = so, se //nolint:forbidigo // as above
	_ = w.Close()
	if l == nil {
		t.Error("oneRound took no lock once the holder let go")
	}
	_ = l.Release()
	out := <-said
	if want := "waiting for acme's round lock: cmd.test"; !strings.Contains(out, want) || !strings.Contains(out, fmt.Sprintf("pid %d", os.Getpid())) {
		t.Errorf("want %q and the holder's pid:\n%s", want, out)
	}
}
