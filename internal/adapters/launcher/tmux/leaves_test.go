package tmux

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// leavesEnv makes this test binary a program that starts another out of every
// job it is in, as a session host is started, writes to the file it names what
// came of it, and exits.
const leavesEnv = "TMUX_TEST_LEAVES"

// outsideEnv says this run is the one fromOutside started: its script sets it,
// since a process WMI makes has none of this one's environment.
const outsideEnv = "TMUX_TEST_OUTSIDE"

// fromOutside runs the calling test again in a process outside every job this one is in, and takes
// its verdict: a hosted runner's own job lets nothing leave, so no run under it can show a program leaving.
func fromOutside(t *testing.T) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	scripts, err := filepath.Glob(filepath.Join("testdata", "outside.*"))
	if err != nil || len(scripts) != 1 {
		t.Fatalf("testdata holds %q, want the one script that starts a run outside: %v", scripts, err)
	}
	script, err := filepath.Abs(scripts[0])
	if err != nil {
		t.Fatal(err)
	}
	dir := isolate.TempDir(t)
	log, done := filepath.Join(dir, "log"), filepath.Join(dir, "done")
	if out, code := isolate.Exec(t, dir, testkit.Clean(os.Environ()), "", script, exe, t.Name(), log, done); code != 0 {
		t.Fatalf("starting the run outside: exit %d\n%s", code, out)
	}
	for end := time.Now().Add(2 * time.Minute); ; time.Sleep(time.Second) { //nolint:forbidigo // the run is no child of this one, so its end is a file to look for
		if _, err := os.Stat(done); err == nil {
			break
		}
		if time.Now().After(end) {
			b, _ := os.ReadFile(log)
			t.Fatalf("the run outside did not end:\n%s", b)
		}
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "--- PASS: "+t.Name()) {
		t.Errorf("the run outside did not pass:\n%s", b)
	}
}

// refusedToLeave is what startsAway writes where a job let nothing leave.
const refusedToLeave = "refused"

// startAway starts this test binary, which then only waits, out of every job
// this process is in.
func startAway() (proc.Tree, error) {
	exe, err := os.Executable()
	if err != nil {
		return proc.Tree{}, err
	}
	return proc.Start(proc.Detached{Path: exe, Env: append(testkit.Clean(os.Environ()), hangEnv+"=1"), Breakaway: true})
}

// startsAway is the program leavesEnv makes, and its exit status.
func startsAway(out string) int {
	tree, err := startAway()
	said := string(tree.ID)
	switch {
	case errors.Is(err, proc.ErrNoBreakaway):
		said = refusedToLeave
	case err != nil:
		said = "error: " + err.Error()
	}
	if err := os.WriteFile(out, []byte(said), 0o600); err != nil {
		return 1
	}
	return 0
}

// On Windows a program a detached run starts out of its jobs is let go, and
// runs on once the run has ended; the same start in a run that is not detached
// is refused, with nothing started. A system that holds no program in a job
// lets it go from either run.
//
// What it costs when this fails: a session host started in a detached run is
// refused, so tests that start a real one are red there; or any run's programs
// may leave it, and a stop leaves them behind.
func TestADetachedRunAloneLetsAProgramLeaveIt(t *testing.T) { //nolint:paralleltest // serial: HoldJob hands on this process's environment, and forwards its interrupt
	probe, err := startAway()
	if errors.Is(err, proc.ErrNoBreakaway) {
		if os.Getenv(outsideEnv) == "" {
			fromOutside(t)
			return
		}
		t.Skip("these tests run in a Windows job that lets nothing leave, as a skein job that is not detached is") //nolint:forbidigo // tests.admission.5: a job that lets nothing leave refuses the start in a detached run too, so the run proves nothing
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proc.EndTreeID(probe.ID, time.Second); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := isolate.TempDir(t)
	said := func(name string, run func(out string) (int, error)) string {
		t.Helper()
		out := filepath.Join(dir, name)
		if code, err := run(out); err != nil || code != 0 {
			t.Fatalf("%s: exit %d, %v", name, code, err)
		}
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	held := func(ctx context.Context, name string) string {
		t.Helper()
		return said(name, func(out string) (int, error) {
			t.Setenv(leavesEnv, out)
			return HoldJob(ctx, io.Discard, []string{exe})
		})
	}
	end := func(tree string) error {
		_, err := proc.EndTreeID(proc.TreeID(tree), time.Second)
		return err
	}
	// go-proc's own run, asked for nothing, tells a system that holds a run's programs from one that can't.
	plain := said("plain", func(out string) (int, error) {
		res, err := proc.Foreground(t.Context(), proc.Fore{Path: exe, Env: append(testkit.Clean(os.Environ()), leavesEnv+"="+out)})
		return res.ShellStatus(), err
	})
	if strings.HasPrefix(plain, "error: ") {
		t.Fatal(plain)
	}
	if plain != refusedToLeave {
		// This system holds no program in a job, so there is none to leave: a run lets a
		// program go, detached or not.
		if err := end(plain); err != nil {
			t.Logf("the plain run's program, which may have ended with its run: %v", err)
		}
		for name, ctx := range map[string]context.Context{"attached": t.Context(), "detached": spec.LettingLeave(t.Context())} {
			tree := held(ctx, name)
			if tree == refusedToLeave || strings.HasPrefix(tree, "error: ") {
				t.Errorf("a program asked to leave a run that is %s: %q, want it let go", name, tree)
				continue
			}
			if err := end(tree); err != nil {
				t.Logf("the %s run's program, which may have ended with its run: %v", name, err)
			}
		}
		return
	}
	if tree := held(t.Context(), "attached"); tree != refusedToLeave {
		t.Errorf("a program asked to leave a run that is not detached: %q, want it refused (ending it: %v)", tree, end(tree))
	}
	tree := held(spec.LettingLeave(t.Context()), "detached")
	if err := end(tree); err != nil {
		t.Errorf("the program that left a detached run: %q, and ending it after the run: %v; want it running until then", tree, err)
	}
}
