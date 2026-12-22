package perf

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The exit notice's stand-ins: a sleeper, and a parent that starts one
// detached and ends, so the sleeper is no child of the test.
const (
	exitSleeper = "exit-sleeper"
	exitParent  = "exit-parent"
	exitLife    = 2 * time.Minute
)

// The exit notice a hosted run measures: go-proc's watcher tells of the end
// of a child, of a process that is not one, and at once of a pid no process
// has and of a pid given again. It prints the time from the kill to the
// notice, and runs only with SKEIN_BENCH=1.
//
// What it costs when this fails: an agent whose session was killed keeps its
// running row, or another process's end is taken for its own.
func TestTheExitNoticeTellsOfEachEnd(t *testing.T) {
	t.Parallel()
	if _, err := os.Stat("/bin/sleep"); os.Getenv("SKEIN_BENCH") != "1" || err != nil {
		t.Log("exit notice   not run: it measures only with SKEIN_BENCH=1, on Linux and macOS")
		return
	}
	const runs = 50
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	w, err := proc.WatchExits(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dir := isolate.TempDir(t)
	next := func() proc.Exit {
		t.Helper()
		select {
		case e := <-w.Exits():
			return e
		case <-time.After(10 * time.Second):
			t.Fatal("no notice in 10 s")
			return proc.Exit{}
		}
	}
	kill := func(pid int) time.Duration {
		t.Helper()
		p, err := os.FindProcess(pid)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Add(pid); err != nil {
			t.Fatal(err)
		}
		at := time.Now()
		if err := p.Kill(); err != nil {
			t.Fatal(err)
		}
		e := next()
		took := time.Since(at)
		if e.PID != pid || e.Err != nil {
			t.Fatalf("the notice for %d: %+v", pid, e)
		}
		return took
	}
	said := func(file string) int {
		t.Helper()
		pid, err := pidOf(ctx, file)
		if err != nil {
			t.Fatalf("no pid said: %v", err)
		}
		return pid
	}

	var child, other []time.Duration
	var gone int
	for i := range runs {
		file := filepath.Join(dir, "child"+strconv.Itoa(i))
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _, _ = testkit.Rerun(ctx, 1<<16, exitSleeper, file)
		}()
		gone = said(file)
		child = append(child, kill(gone))
		<-done // reaped

		file = filepath.Join(dir, "other"+strconv.Itoa(i))
		if code, out, err := testkit.Rerun(ctx, 1<<16, exitParent, file); err != nil || code != 0 {
			t.Fatalf("the parent: exit %d, %v:\n%s", code, err, out)
		}
		other = append(other, kill(said(file)))
	}

	if err := w.Add(gone); err != nil {
		t.Fatal(err)
	}
	if e := next(); !errors.Is(e.Err, proc.ErrNoProcess) {
		t.Errorf("a pid gone and reaped: %v, want ErrNoProcess", e.Err)
	}

	t.Log("\n" + fmt.Sprintf("exit notice, kill to notice, %d each\n%s\n%s\npid gone and reaped: no process, at once\n%s",
		runs, spread("child", child), spread("non-child", other), reusedPid(t, ctx, w, dir, next)))
}

// spread is one row of the exit notice's table.
func spread(of string, d []time.Duration) string {
	slices.Sort(d)
	return fmt.Sprintf("%-10s p50 %v  p99 %v  max %v", of, d[len(d)/2], d[len(d)*99/100], d[len(d)-1])
}

// reusedPid gives a gone process's pid to another and watches for the first,
// which only Linux as root can force, through ns_last_pid; elsewhere it says
// the case was not run.
func reusedPid(t *testing.T, ctx context.Context, w *proc.ExitWatcher, dir string, next func() proc.Exit) string {
	t.Helper()
	const lastPID = "/proc/sys/kernel/ns_last_pid"
	f, err := os.OpenFile(lastPID, os.O_WRONLY, 0)
	if err != nil {
		return "pid reused: not run, ns_last_pid is not writable here (Linux as root only)"
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	// start runs a sleeper and is its pid, its end and what ends it.
	start := func(name string) (int, chan struct{}, context.CancelFunc) {
		t.Helper()
		sctx, stop := context.WithCancel(ctx)
		file := filepath.Join(dir, name)
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _, _ = testkit.Rerun(sctx, 1<<16, exitSleeper, file)
		}()
		pid, err := pidOf(ctx, file)
		if err != nil {
			t.Fatalf("no pid said: %v", err)
		}
		return pid, done, stop
	}
	pid, done, stop := start("reuse-first")
	born, err := proc.StartOf(pid)
	if err != nil {
		t.Fatal(err)
	}
	stop()
	<-done
	<-time.After(50 * time.Millisecond) // a start is read in clock ticks
	for i := range 20 {
		if err := os.WriteFile(lastPID, []byte(strconv.Itoa(pid-1)), 0); err != nil {
			t.Fatal(err)
		}
		again, ended, end := start("reuse" + strconv.Itoa(i))
		if again == pid {
			defer func() { end(); <-ended }()
			if err := w.AddBorn(pid, born); err != nil {
				t.Fatal(err)
			}
			if e := next(); !errors.Is(e.Err, proc.ErrReused) {
				t.Errorf("a pid given again: %v, want ErrReused", e.Err)
			}
			return "pid reused: told as another process, never as an exit"
		}
		end()
		<-ended
	}
	return "pid reused: not run, the pid was not given again in 20 tries"
}

// exitStandIn is a rerun test binary as the exit notice's sleeper: it
// writes its pid to file and sleeps.
func exitStandIn(t *testing.T, file string) {
	t.Helper()
	part := file + ".part"
	if err := os.WriteFile(part, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(part, file); err != nil {
		t.Fatal(err)
	}
	<-time.After(exitLife)
}

// orphanStandIn is a rerun test binary as a parent that ends: it starts a
// sleep of the system's, detached, and writes that pid to file.
func orphanStandIn(t *testing.T, file string) {
	t.Helper()
	tree, err := proc.Start(proc.Detached{Path: "/bin/sleep", Args: []string{"120"}, Env: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strconv.Itoa(tree.Leader.Pid())+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}
