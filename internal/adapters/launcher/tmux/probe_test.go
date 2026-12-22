package tmux

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The first start asks the fake tmux how it reports a pane that exited 7. One
// that answers "1 0", as psmux v3.4.0 does, still starts the session, and
// marks it before it labels it, so no listing shows a session whose 0 would
// be believed. The launcher says why the status is unread, naming the
// program, its version and the tmux that reports it; the probe leaves no
// session, and the answer is kept, so a second start asks nothing. One that
// answers "1 7" starts with no mark and nothing to say.
//
// What it costs when this fails: skein starts no agent on a Windows PC, or
// starts one whose crash reads as a clean end, which nothing starts again.
func TestATmuxThatHidesTheExitCodeStillStartsASessionAndMarksIt(t *testing.T) {
	ctx := context.Background()
	dir := fakeTmux(t)
	t.Setenv("SKEIN_FAKE_TMUX_PROBE", "0")
	tm := &Launcher{Run: Exec}
	if tm.HidesExit() != "" {
		t.Errorf("a tmux nobody asked hides: %q", tm.HidesExit())
	}
	if _, err := tm.Start(ctx, "acme", "hub", spec.Command{Argv: []string{"claude"}}); err != nil {
		t.Fatalf("a tmux that reports 1 0: %v", err)
	}
	for _, want := range []string{"tmux fake", `"1 0"`, needed} {
		if !strings.Contains(tm.HidesExit(), want) {
			t.Errorf("why the status is unread has no %s: %q", want, tm.HidesExit())
		}
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "sessions")); len(left) != 1 || left[0].Name() != "acme_hub" {
		t.Errorf("sessions: %v", left)
	}
	if mark, _ := os.ReadFile(filepath.Join(dir, "sessions", "acme_hub", "opt"+exitMark)); string(mark) != "unread" {
		t.Errorf("the session's %s is %q, want unread", exitMark, mark)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls.log"))
	lines := strings.Split(string(calls), "\n")
	if i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "new-session ") }); i < 0 || len(lines) < i+3 ||
		!strings.Contains(lines[i+1], exitMark) || !strings.Contains(lines[i+2], "@skein-project") {
		t.Errorf("the mark is not set before the labels:\n%s", calls)
	}
	before, _ := os.ReadFile(filepath.Join(dir, "probe.log"))
	if _, err := tm.Start(ctx, "acme", "lead", spec.Command{Argv: []string{"claude"}}); err != nil {
		t.Errorf("a second start: %v", err)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "probe.log")); len(before) == 0 || string(after) != string(before) {
		t.Errorf("a second start asked tmux again:\n%s", strings.TrimPrefix(string(after), string(before)))
	}
	if mark, _ := os.ReadFile(filepath.Join(dir, "sessions", "acme_lead", "opt"+exitMark)); string(mark) != "unread" {
		t.Errorf("the second session's %s is %q, want unread", exitMark, mark)
	}

	dir = fakeTmux(t)
	t.Setenv("SKEIN_FAKE_TMUX_PROBE", "7")
	tm = &Launcher{Run: Exec}
	if _, err := tm.Start(ctx, "acme", "hub", spec.Command{Argv: []string{"claude"}}); err != nil {
		t.Fatalf("a tmux that reports 1 7: %v", err)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "sessions")); len(left) != 1 || left[0].Name() != "acme_hub" {
		t.Errorf("sessions: %v", left)
	}
	if _, err := os.Stat(filepath.Join(dir, "sessions", "acme_hub", "opt"+exitMark)); err == nil || tm.HidesExit() != "" {
		t.Errorf("a tmux that reports the code is marked (%v), or hides: %q", err, tm.HidesExit())
	}
}

// How a session ended, against the fake, read by a launcher that started
// nothing, as skein status in a process of its own reads the Engine's
// sessions: the session carries the mark, so no probe runs. On a tmux that
// hides the code a dead pane's 0 is unread; on one that reports it the 0 is
// the process's own. A status other than 0 is believed from either.
//
// What it costs when this fails: on a Windows PC a crashed agent reads as
// one that finished, and stays down; or on a Mac an agent that finished
// reads as a crash, and is started again.
func TestADeadPanesZeroIsUnreadOnATmuxThatHidesTheCode(t *testing.T) { //nolint:paralleltest // serial: it sets the fake tmux's environment
	ctx := context.Background()
	rows := []struct {
		probe, dead string
		exit        int // -1: unread
	}{
		{"0", "0", -1},
		{"0", "137", 137},
		{"7", "0", 0},
		{"7", "137", 137},
	}
	for _, c := range rows {
		dir := fakeTmux(t)
		t.Setenv("SKEIN_FAKE_TMUX_PROBE", c.probe)
		h, err := (&Launcher{Run: Exec}).Start(ctx, "acme", "hub", spec.Command{Argv: []string{"claude"}})
		if err != nil {
			t.Fatal(err)
		}
		reader := &Launcher{Run: Exec}
		if hold, _, err := reader.State(ctx, h); err != nil || hold.Is != spec.HoldHeld || hold.Exit != nil {
			t.Errorf("probe %s, a live pane: %+v %v", c.probe, hold, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "sessions", h.Key, "dead"), []byte(c.dead), 0o600); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(filepath.Join(dir, "probe.log"))
		hold, _, err := reader.State(ctx, h)
		got := "unread"
		if hold.Exit != nil {
			got = strconv.Itoa(*hold.Exit)
		}
		want := "unread"
		if c.exit >= 0 {
			want = strconv.Itoa(c.exit)
		}
		if err != nil || hold.Is != spec.HoldGone || got != want {
			t.Errorf("probe %s, a pane dead with %s: %+v (exit %s) %v, want gone with exit %s", c.probe, c.dead, hold, got, err, want)
		}
		if after, _ := os.ReadFile(filepath.Join(dir, "probe.log")); len(before) == 0 || string(after) != string(before) {
			t.Errorf("probe %s: reading a state asked tmux how it reports a dead pane:\n%s", c.probe, strings.TrimPrefix(string(after), string(before)))
		}
	}
}

// A start whose mark cannot be set closes the session it just made, as one
// whose label cannot be set does.
//
// What it costs when this fails: a session runs on a tmux that hides the
// code with nothing to say so, and its crash reads as a clean end (R5).
func TestAStartWhoseMarkFailsLeavesNoSession(t *testing.T) {
	d := fakeTmux(t)
	t.Setenv("SKEIN_FAKE_TMUX_PROBE", "0")
	t.Setenv("SKEIN_FAKE_TMUX_FAIL", exitMark)
	if _, err := (&Launcher{Run: Exec}).Start(context.Background(), "acme", "hub", spec.Command{Argv: []string{"claude"}}); err == nil {
		t.Fatal("a start whose mark failed returned no error")
	}
	if _, err := os.Stat(filepath.Join(d, "sessions", "acme_hub")); !os.IsNotExist(err) {
		t.Errorf("the unmarked session is still there: %v", err)
	}
	// the guard's other side: the same tmux, its mark set, starts
	t.Setenv("SKEIN_FAKE_TMUX_FAIL", "")
	if _, err := (&Launcher{Run: Exec}).Start(context.Background(), "acme", "hub", spec.Command{Argv: []string{"claude"}}); err != nil {
		t.Errorf("the same start with nothing failing: %v", err)
	}
}

// The probe pane is one string, "exit 7", sent through
// respawn-pane once remain-on-exit is set, so tmux runs it through its own
// default shell: sh on Unix, and whatever psmux runs on a Windows PC, where
// there is no sh. The answer decides the same way whatever the shell: a pane
// that reports 7 tells the code, one that reports 0 hides it, and neither is
// an error.
//
// What it costs when this fails: on a Windows PC the probe asks psmux to run
// a program it has not got, and skein says it could not ask instead of
// starting the session with its status unread.
func TestTheProbeTellsATmuxThatHidesTheCodeThroughTmuxsOwnShell(t *testing.T) { //nolint:paralleltest // serial: it sets the fake tmux's environment
	ctx := context.Background()
	rows := []struct {
		status string
		hides  bool
	}{{"7", false}, {"0", true}}
	for _, c := range rows {
		dir := fakeTmux(t)
		t.Setenv("SKEIN_FAKE_TMUX_PROBE", c.status)
		tm := &Launcher{Run: Exec}
		if err := tm.probe(ctx, probeCommand); err != nil {
			t.Errorf("a pane that reports %s: %v", c.status, err)
		}
		if got := tm.HidesExit(); c.hides != (got != "") || c.hides != strings.Contains(got, `"1 0"`) {
			t.Errorf("a pane that reports %s: hides %q, want hiding %v", c.status, got, c.hides)
		}
		log, _ := os.ReadFile(filepath.Join(dir, "probe.log"))
		if lines := strings.Split(string(log), "\n"); len(lines) < 3 || strings.Contains(lines[0], "--") ||
			!strings.HasPrefix(lines[1], "set-option ") || !strings.HasSuffix(lines[2], ": exit 7") || !strings.HasPrefix(lines[2], "respawn-pane -k -t ") {
			t.Errorf("the probe sent tmux:\n%s\nwant a bare new-session, remain-on-exit, then respawn-pane into \"exit 7\"", log)
		}
		if left, _ := os.ReadDir(filepath.Join(dir, "sessions")); len(left) != 0 {
			t.Errorf("the probe left sessions: %v", left)
		}
	}
}

// A tmux that could not be asked refuses the start, and is asked again at
// the next: nothing is started on a tmux whose answer is unknown.
//
// What it costs when this fails: a session starts unmarked on a tmux that
// hides the code, and its crash reads as a clean end.
func TestATmuxThatCouldNotBeAskedStartsNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := &recorder{err: exit(1)}
	tm := &Launcher{Run: r.run}
	if _, err := tm.Start(ctx, "acme", "hub", spec.Command{Argv: []string{"claude"}}); err == nil || !strings.Contains(err.Error(), "asking tmux how it reports a dead pane") {
		t.Fatalf("a tmux that could not be asked: %v", err)
	}
	own := func() (n int) {
		for _, c := range r.ran {
			if !strings.Contains(c, "skein-probe-") {
				n++
			}
		}
		return n
	}
	if len(r.ran) == 0 || own() != 0 {
		t.Errorf("it ran past the probe: %v", r.ran)
	}
	r.err = nil
	if _, err := tm.Start(ctx, "acme", "hub", spec.Command{Argv: []string{"claude"}}); err != nil || own() != 4 {
		t.Errorf("the next start, of a tmux that answers: %v, ran %v", err, r.ran)
	}
}
