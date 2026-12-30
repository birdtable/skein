package hatch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

func fake(t *testing.T) string {
	t.Helper()
	p := standin.Place(t, isolate.TempDir(t), "hatch")
	t.Setenv(Var, p)
	return p
}

func TestArgvRefusesWhatReadsAsAFlag(t *testing.T) {
	t.Parallel()
	if a, err := Argv("arm", ".githooks", "refs/remotes/origin/main"); err != nil || strings.Join(a, " ") != "hook arm --hooks .githooks --from refs/remotes/origin/main" {
		t.Fatalf("Argv = %q, %v", a, err)
	}
	for _, c := range [][3]string{{"rm", "hooks", "r"}, {"arm", "-x", "r"}, {"armed", "hooks", "--exec"}, {"arm", "", "r"}} {
		if _, err := Argv(c[0], c[1], c[2]); err == nil {
			t.Errorf("Argv%q took it", c)
		}
	}
}

func TestEnvDropsEveryGitVariable(t *testing.T) {
	t.Parallel()
	got := Env([]string{"PATH=box-bin", "GIT_DIR=/x", "git_config_count=1", "GIT_CONFIG_KEY_0=core.hooksPath", "HELD=1"})
	want := []string{"PATH=box-bin", "HELD=1", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}
	if !slices.Equal(got, want) {
		t.Fatalf("Env = %q, want %q", got, want)
	}
}

func TestATestNeverRunsTheMachinesHatch(t *testing.T) {
	t.Setenv(Var, "")
	if _, _, err := (Armer{}).Armed(context.Background(), t.TempDir(), "hooks", "refs/remotes/origin/main"); !errors.Is(err, ErrInTest) {
		t.Fatalf("err = %v, want ErrInTest", err)
	}
	t.Setenv(Var, "hatch")
	if err := (Armer{}).Arm(context.Background(), t.TempDir(), "hooks", "refs/remotes/origin/main"); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("a relative %s ran: %v", Var, err)
	}
}

// TestArmedReadsHatchsExits: 0 is armed, 1 is not with hatch's reason, and
// a refusal is an error in hatch's words, never "armed".
func TestArmedReadsHatchsExits(t *testing.T) {
	fake(t)
	dir, ctx := t.TempDir(), context.Background()
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("SKEIN_FAKE_HATCH_LOG", log)
	t.Setenv("GIT_DIR", "/elsewhere") // taken out: the fake refuses it as arm does
	if ok, why, err := (Armer{}).Armed(ctx, dir, ".githooks", "refs/remotes/origin/main"); !ok || why != "" || err != nil {
		t.Fatalf("exit 0: %v %q %v", ok, why, err)
	}
	t.Setenv("SKEIN_FAKE_HATCH_ARMED", "1")
	if ok, why, err := (Armer{}).Armed(ctx, dir, ".githooks", "refs/remotes/origin/main"); ok || !strings.Contains(why, "core.hooksPath is not set") || err != nil {
		t.Fatalf("exit 1: %v %q %v", ok, why, err)
	}
	t.Setenv("SKEIN_FAKE_HATCH_ARMED", "2")
	if ok, _, err := (Armer{}).Armed(ctx, dir, ".githooks", "refs/remotes/origin/main"); ok || err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("exit 2: %v %v", ok, err)
	}
	t.Setenv("SKEIN_FAKE_HATCH_ARM", "2")
	if err := (Armer{}).Arm(ctx, dir, ".githooks", "refs/remotes/origin/main"); err == nil || !strings.Contains(err.Error(), "post-checkout") {
		t.Fatalf("arm exit 2: %v", err)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	resolved, _ := filepath.EvalSymlinks(dir)
	if first, _, _ := strings.Cut(string(b), "\n"); first != resolved+"|hook armed --hooks .githooks --from refs/remotes/origin/main" {
		t.Fatalf("ran %q", first)
	}
}

// TestAStopEndsHatchsTree: a hatch told to stop is ended with every
// process it started, through go-proc's stop. Before, the stop was an
// os.Interrupt to hatch alone, an error on Windows, and a hatch that ignored
// it was killed after the grace with its children left running. The fake
// does not end at a stop signal and starts a child it waits on; the child must be gone once
// Armed returns. Cleanup stops hatch, waits for Armed and ends whatever hold
// the stand-in left, so no child outlives the test even where its pid was
// never read.
func TestAStopEndsHatchsTree(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	program := standin.Place(t, isolate.TempDir(t), "hatch")
	t.Setenv(Var, program)
	t.Setenv("SKEIN_FAKE_HATCH_CHILD", pidFile)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var pid int
	var born proc.Born
	done, returned := make(chan error, 1), make(chan struct{})
	t.Cleanup(func() {
		cancel()
		select {
		case <-returned:
		case <-time.After(30 * time.Second):
			t.Error("Armed did not return once stopped")
		}
		standin.EndLeft(t, program)
	})
	go func() {
		defer close(returned)
		_, _, err := (Armer{}).Armed(ctx, dir, ".githooks", "refs/remotes/origin/main")
		done <- err
	}()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for wait := time.After(10 * time.Second); pid == 0; {
		select {
		case <-wait:
			t.Fatal("the fake never wrote its child's pid")
		case <-tick.C:
		}
		b, err := os.ReadFile(pidFile)
		if err != nil || !strings.HasSuffix(string(b), "\n") {
			continue
		}
		if pid, err = strconv.Atoi(strings.TrimSpace(string(b))); err != nil {
			t.Fatal(err)
		}
		if born, err = proc.StartOf(pid); err != nil {
			t.Fatalf("the child %d: %v", pid, err)
		}
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Armed did not return once stopped")
	}
	for wait := time.After(2 * time.Second); ; {
		b, err := proc.StartOf(pid)
		if errors.Is(err, proc.ErrNoProcess) || err == nil && !b.Equal(born) {
			return
		}
		select {
		case <-wait:
			t.Fatalf("hatch's child %d outlived the stop (%v)", pid, err)
		case <-tick.C:
		}
	}
}
