package tmux

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// fakeTmux points SKEIN_TMUX at skein's tmux stand-in, with a state folder
// of the test's own, and returns that folder. The stand-in is a program, so it
// gets the minute the acceptance suite gives it (clitest): on a loaded machine
// one call can take past 10 s, the limit for the machine's own tmux (#359). A
// hang still fails, at the minute.
func fakeTmux(t *testing.T) string {
	t.Helper()
	p := standin.Place(t, t.TempDir(), "tmux")
	dir := t.TempDir()
	t.Setenv("SKEIN_TMUX", p)
	t.Setenv("SKEIN_TMUX_TIMEOUT", "60s")
	t.Setenv("SKEIN_FAKE_TMUX_DIR", dir)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	return dir
}

// Under go test the runner never reaches the machine's tmux: without
// SKEIN_TMUX it refuses, a relative SKEIN_TMUX is refused, and nothing but
// tmux is run at all.
//
// What it costs when this fails: a test run starts or kills a real tmux
// session on the developer's machine, which may be a working agent's.
func TestTheRunnerNeverRunsTheMachinesTmuxInATest(t *testing.T) {
	ctx := context.Background()
	t.Setenv("SKEIN_TMUX", "")
	if _, err := Exec(ctx, []string{"tmux", "list-sessions"}); !errors.Is(err, ErrTmuxInTest) {
		t.Errorf("no SKEIN_TMUX: %v", err)
	}
	t.Setenv("SKEIN_TMUX", "fake/tmux")
	if _, err := Exec(ctx, []string{"tmux", "list-sessions"}); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Errorf("relative: %v", err)
	}
	for _, argv := range [][]string{nil, {"sh", "-c", "true"}, {"claude", "--bg"}, {"superset", "ws"}} {
		if _, err := Exec(ctx, argv); !errors.Is(err, ErrNotTmux) {
			t.Errorf("%v: %v", argv, err)
		}
	}
}

// T-100, the tmux launcher through the runner that runs, against the fake:
// a start lists by its label, a second project's session is never this
// one's, a dead pane is gone with its exit status, a close closes, and a
// close of a closed session is not an error.
//
// What it costs when this fails: skein loses track of what it started, or
// counts another project's agents as its own.
func TestTmuxRunsThroughTheRunnerAgainstTheFake(t *testing.T) {
	dir := fakeTmux(t)
	ctx := context.Background()
	tm := &Launcher{Run: Exec}
	h, err := tm.Start(ctx, "acme", "builder-2", cmd)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tm.Start(ctx, "acme-web", "hub", spec.Command{Argv: []string{"claude"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := tm.Start(ctx, "acme", "builder-2", cmd); err == nil {
		t.Error("a second start of one name went through")
	}
	got, err := tm.List(ctx, "acme")
	if err != nil || len(got) != 1 || got[0].Agent != "builder-2" || got[0].Key != "acme_builder-2" {
		t.Fatalf("list: %v %+v", err, got)
	}
	all, err := tm.ListAll(ctx)
	if err != nil || len(all) != 2 {
		t.Fatalf("list all: %v %+v", err, all)
	}
	argv, _ := os.ReadFile(filepath.Join(dir, "sessions", "acme_builder-2", "argv"))
	if !strings.Contains(string(argv), "--session-id\n0f1e2d3c") || !strings.Contains(string(argv), "Pick up your next ticket.") {
		t.Errorf("argv as tmux got it:\n%s", argv)
	}
	if hold, _, err := tm.State(ctx, h); err != nil || hold.Is != spec.HoldHeld {
		t.Errorf("state: %v %+v", err, hold)
	}
	if err := os.WriteFile(filepath.Join(dir, "sessions", "acme_builder-2", "dead"), []byte("137"), 0o600); err != nil {
		t.Fatal(err)
	}
	if hold, _, err := tm.State(ctx, h); err != nil || hold.Is != spec.HoldGone || hold.Exit == nil || *hold.Exit != 137 {
		t.Errorf("dead pane: %v %+v", err, hold)
	}
	if err := tm.Close(ctx, h, time.Second); err != nil {
		t.Fatal(err)
	}
	if err := tm.Close(ctx, h, time.Second); err != nil {
		t.Errorf("a second close: %v", err)
	}
	if hold, _, _ := tm.State(ctx, h); hold.Is != spec.HoldGone {
		t.Errorf("after close: %+v", hold)
	}
	if got, err := tm.List(ctx, "acme"); err != nil || len(got) != 0 {
		t.Errorf("after close: %v %+v", err, got)
	}
}

// A tmux that fails is an error that keeps its exit status, never a list
// of nothing that reads as "nothing runs" (R5).
func TestAFailingTmuxIsAnError(t *testing.T) {
	fakeTmux(t)
	ctx := context.Background()
	tm := &Launcher{Run: Exec}
	if _, err := tm.Start(ctx, "acme", "hub", spec.Command{Argv: []string{"claude"}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_FAKE_TMUX_FAIL", "new-session")
	_, err := tm.Start(ctx, "acme", "lead", spec.Command{Argv: []string{"claude"}})
	var ee *ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 1 || !strings.Contains(ee.Error(), "told to fail") {
		t.Errorf("%v", err)
	}
}

// A start whose label cannot be set closes the session it just made, so a
// failed start leaves nothing running that List cannot find (R2). It
// fails against the start that returned with the session still up.
func TestAStartWhoseLabelFailsLeavesNoSession(t *testing.T) {
	d := fakeTmux(t)
	ctx := context.Background()
	tm := &Launcher{Run: Exec}
	t.Setenv("SKEIN_FAKE_TMUX_FAIL", "@skein-agent")
	if _, err := tm.Start(ctx, "acme", "hub", spec.Command{Argv: []string{"claude"}}); err == nil {
		t.Fatal("a start whose label failed returned no error")
	}
	t.Setenv("SKEIN_FAKE_TMUX_FAIL", "")
	if _, err := os.Stat(filepath.Join(d, "sessions", "acme_hub")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the unlabelled session is still there: %v", err)
	}
}

// A tmux that does not answer is cut off at its limit, named in the error:
// 10 s for the machine's own, SKEIN_TMUX_TIMEOUT for one SKEIN_TMUX names
// (the acceptance suite's fake, given a minute on a loaded machine), and a
// limit that does not parse is the 10 s. A hang still fails either way.
//
// What it costs when this fails: a push is refused on a box that is merely
// busy, or the machine's own tmux is given the suite's minute.
func TestATmuxThatDoesNotAnswerIsCutOffAtItsLimit(t *testing.T) {
	slow := filepath.Join(t.TempDir(), "tmux")
	if err := os.WriteFile(slow, []byte("#!/bin/sh\nexec sleep 30\n"), 0o700); err != nil { //nolint:gosec // a test's own script
		t.Fatal(err)
	}
	t.Setenv("SKEIN_TMUX", slow)
	t.Setenv("SKEIN_TMUX_TIMEOUT", "300ms")
	_, err := Exec(context.Background(), []string{"tmux", "list-sessions"})
	if err == nil || !strings.Contains(err.Error(), "did not answer in 300ms") {
		t.Errorf("a tmux that never answered: %v", err)
	}
	for _, bad := range []string{"", "soon", "-1s", "0"} {
		t.Setenv("SKEIN_TMUX_TIMEOUT", bad)
		if got := execTimeout(environ.Env{}); got != ExecTimeout {
			t.Errorf("SKEIN_TMUX_TIMEOUT=%q: %v", bad, got)
		}
	}
	// #359: a call to the fake that a loaded machine holds past 10 s is not a
	// hang, so the fake gets the acceptance suite's minute. Three launcher
	// tests failed on the 10 s under load 18, one by a kill-session the limit
	// cut off, which left the session it was closing.
	t.Setenv("SKEIN_TMUX", slow)
	t.Setenv("SKEIN_TMUX_TIMEOUT", "60s")
	if got := execTimeout(environ.Env{}); got != time.Minute {
		t.Errorf("the fake's limit is %s, not a minute", got)
	}
	t.Setenv("SKEIN_TMUX", "")
	if got := execTimeout(environ.Env{}); got != ExecTimeout {
		t.Errorf("the machine's own tmux keeps %s, got %s", ExecTimeout, got)
	}
}
