package perf

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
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
// has. It prints the time from the kill to the
// notice, and runs only with SKEIN_BENCH=1.
//
// What it costs when this fails: an agent whose session was killed keeps its
// running row.
func TestTheExitNoticeTellsOfEachEnd(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("sleep"); os.Getenv("SKEIN_BENCH") != "1" || err != nil {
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
		p := standin.Note(pid)
		if err := w.Add(pid); err != nil {
			t.Fatal(err)
		}
		at := time.Now()
		if err := p.Signal(os.Kill); err != nil {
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

	t.Log("\n" + fmt.Sprintf("exit notice, kill to notice, %d each\n%s\n%s\npid gone and reaped: no process, at once\npid reused: not measured here",
		runs, spread("child", child), spread("non-child", other)))
}

// spread is one row of the exit notice's table.
func spread(of string, d []time.Duration) string {
	slices.Sort(d)
	return fmt.Sprintf("%-10s p50 %v  p99 %v  max %v", of, d[len(d)/2], d[len(d)*99/100], d[len(d)-1])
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
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := proc.Start(proc.Detached{Path: sleep, Args: []string{"120"}, Env: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strconv.Itoa(tree.Leader.Pid())+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}
