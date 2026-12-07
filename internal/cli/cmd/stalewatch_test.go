package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// aBinary is an executable stand-in for a skein binary, by its real path.
func aBinary(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "skein")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o700); err != nil { //nolint:gosec // an executable stand-in
		t.Fatal(err)
	}
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// B-655: a foreground watch that is not the installed skein says so once,
// in its first round, by its pid, and how to restart it; its next rounds
// say nothing more.
//
// What it costs when this fails: a watch started before an upgrade decides
// starts on the old binary beside hand-run starts on the new one, and
// nobody can tell.
func TestAWatchSaysOnceItIsNotTheInstalledSkein(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	dryRun(t, false)
	installed := aBinary(t)
	swap(t, &installedSkein, func(paths.Dirs) (string, string) { return installed, "PATH" })
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	out, _ := capture(t, func() int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
				n := 0
				for _, l := range lines(t) {
					if strings.HasPrefix(l, "watch ") {
						n++
					}
				}
				if n >= 2 {
					break
				}
			}
			cancel()
		}()
		return watchFleet(ctx, fl)
	})
	want := fmt.Sprintf("acme's watch (pid %d) runs skein ", os.Getpid())
	flat := strings.Join(strings.Fields(out), " ")
	if !strings.Contains(flat, want) || !strings.Contains(flat, "and the installed skein is "+installed+" (named by PATH): restart it: stop it where it runs (^C)") {
		t.Fatalf("the watch's word:\n%s", out)
	}
	if n := strings.Count(flat, want); n != 1 {
		t.Errorf("said %d times:\n%s", n, out)
	}
}

// B-655: doctor and status name the running watch whose binary is not the
// installed skein, by its pid and both builds, with the step that restarts
// it, and say nothing of one that is.
//
// What it costs when this fails: the watch's own log is the only place the
// gap shows, which nobody reads.
func TestDoctorAndStatusNameAWatchThatRunsAnotherSkein(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	installed, old := aBinary(t), aBinary(t)
	swap(t, &installedSkein, func(paths.Dirs) (string, string) { return installed, "PATH" })
	lockFile, err := projectFile(envDirs(t), "acme", "watch.lock")
	if err != nil {
		t.Fatal(err)
	}
	lock, _, err := plan.LockWatchAs(t.Context(), lockFile, time.Now().Add(time.Minute), plan.Watching{Binary: old, Build: "v0.1.6 (ef91c6e)"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Release() })
	want := fmt.Sprintf("acme's watch (pid %d) runs skein v0.1.6 (ef91c6e) from %s, and the installed skein is %s (named by PATH): restart it: stop it where it runs (^C)", os.Getpid(), old, installed)
	if got := rosterWatchStale(envDirs(t), p.file); got == "" || !strings.HasPrefix(got, want) {
		t.Errorf("doctor's:\n%s\nwant\n%s", got, want)
	}
	r, code := ReadStatus(context.Background(), envDirs(t), p.file)
	if code != 0 && code != ending.Code(ending.Failed) {
		t.Fatalf("status: %d", code)
	}
	if !strings.HasPrefix(r.Watch, want) {
		t.Errorf("status's: %q", r.Watch)
	}
	swap(t, &installedSkein, func(paths.Dirs) (string, string) { return old, "PATH" })
	if got := rosterWatchStale(envDirs(t), p.file); got != "" {
		t.Errorf("a watch on the installed skein: %s", got)
	}
}

// B-655: a watch on the installed path whose binary changed after it
// started is named, and a launchd watch's step is up --apply --watch,
// which runs it again (launchd.go's stale), never a second restart of its
// own.
//
// What it costs when this fails: make install over the watch's binary goes
// unseen, or a launchd watch is told to restart by hand.
func TestAWatchWhoseBinaryChangedSinceItStartedIsNamed(t *testing.T) {
	bin := aBinary(t)
	swap(t, &installedSkein, func(paths.Dirs) (string, string) { return bin, "PATH" })
	held := plan.Watching{PID: 7, Since: time.Now().Add(-time.Hour), Binary: bin, Build: "v0.1.6 (ef91c6e)", Service: true}
	got := watchStaleLine(envDirs(t), "acme", held)
	if !strings.Contains(got, "acme's watch (pid 7) runs skein v0.1.6 (ef91c6e), and "+bin+" has changed since it started") ||
		!strings.Contains(got, "skein up --apply --watch from the installed skein runs it again") {
		t.Errorf("%s", got)
	}
	held.Since = time.Now().Add(time.Hour)
	if got := watchStaleLine(envDirs(t), "acme", held); got != "" {
		t.Errorf("unchanged since: %s", got)
	}
}

// A watch the Engine runs records itself as the login service's, on Linux
// as on macOS: the Engine names its fleet in the worker's environment, and
// its stale line's step is up --apply --watch, which runs it again.
//
// What it costs when this fails: a stale watch in the Engine is told to
// stop where it runs with ^C and start in the foreground, which no terminal
// holds.
func TestAWatchSystemdRunsIsGivenTheServiceStep(t *testing.T) {
	newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &systemdHere, true)
	t.Setenv("XPC_SERVICE_NAME", "")
	t.Setenv(watchUnitVar, "")
	runsAs(t, filepath.Join(isolate.TempDir(t), "skein"))
	_, u, err := engineUnit(envDirs(t))
	if err != nil {
		t.Fatal(err)
	}
	if u.Env[watchUnitVar] != u.Label {
		t.Fatalf("the unit's environment does not name it: %v", u.Env)
	}
	if thisWatch("acme").Service {
		t.Fatal("a watch no Engine runs records itself as the login service's")
	}
	t.Setenv(engineFleetVar, "acme")
	held := thisWatch("acme")
	if !held.Service {
		t.Fatalf("the watch systemd runs records itself as a terminal's: %+v", held)
	}
	bin := aBinary(t)
	swap(t, &installedSkein, func(paths.Dirs) (string, string) { return bin, "PATH" })
	held.PID, held.Since, held.Binary, held.Build = 7, time.Now().Add(-time.Hour), bin, "v0.1.6 (ef91c6e)"
	got := watchStaleLine(envDirs(t), "acme", held)
	if !strings.Contains(got, "skein up --apply --watch from the installed skein runs it again") || strings.Contains(got, "^C") {
		t.Errorf("%s", got)
	}
}

// B-655: status, with no watch running, leaves the watch's lock as it is:
// it peeks, and never takes or writes it.
//
// What it costs when this fails: status rewrites the lock with its own pid,
// and a watch starting then is refused "runs already (pid <status's>)".
func TestStatusLeavesAFreeWatchLockAsItIs(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	lockFile, err := projectFile(envDirs(t), "acme", "watch.lock")
	if err != nil {
		t.Fatal(err)
	}
	lock, _, err := plan.LockWatchAs(t.Context(), lockFile, time.Now().Add(-time.Hour), plan.Watching{Binary: "/old/skein", Build: "v0.1.6 (ef91c6e)"})
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(lockFile) //nolint:gosec // the test's own lock
	if _, code := ReadStatus(context.Background(), envDirs(t), p.file); code != 0 && code != ending.Code(ending.Failed) {
		t.Fatalf("status: %d", code)
	}
	_ = rosterWatchStale(envDirs(t), p.file)
	if after, _ := os.ReadFile(lockFile); string(after) != string(before) { //nolint:gosec // the test's own lock
		t.Errorf("status wrote the lock:\n%s\nwas\n%s", after, before)
	}
}

// B-655: a launchd watch whose lock names another build than this binary's
// is run again by up --apply --watch, though its binary's file is no newer
// than the watch: a release's archive keeps its build time.
//
// What it costs when this fails: after an untar, up --apply --watch leaves
// the launchd watch on the old build, while status says it restarts it.
func TestUpRunsAgainALaunchdWatchOfAnotherBuild(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &launchdHere, true)
	onlyTheFake(t)
	dryRun(t, false)
	bin := aBinary(t)
	runsAs(t, bin)
	t.Setenv("PATH", "/usr/bin:/bin")
	swap(t, &thisBuild, Build("v0.1.7", "1234567"))
	if _, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) }); code != 0 {
		t.Fatalf("load: %d", code)
	}
	lockFile, _ := projectFile(envDirs(t), "acme", "watch.lock")
	lock, _, err := plan.LockWatchAs(t.Context(), lockFile, time.Now().Add(time.Hour), plan.Watching{Binary: bin, Build: "v0.1.6 (ef91c6e)", Service: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Release() })
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Watch: true}) })
	if flat := strings.Join(strings.Fields(out), " "); code != 0 || !strings.Contains(flat, "kickstart dev.skein.engine the watch runs skein v0.1.6 (ef91c6e), and this is "+thisBuild.String()) {
		t.Errorf("exit %d\n%s", code, out)
	}
}
