package proc

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A detached run is started broken out of its caller's jobs and lets a
// program of its own leave its job, with the program, words, folder and
// environment it was given.
//
// What it costs when this fails: on Windows a gate started with --detach
// ends with the tool call that started it, and has no verdict; or no session
// host can be started from inside it.
func TestADetachedRunIsBrokenOutOfItsCallersJobsAndAllowsBreakaway(t *testing.T) {
	t.Parallel()
	args, env := []string{"job", "check"}, []string{"A=1"}
	exe, dir := filepath.FromSlash("/box/skein"), filepath.FromSlash("/box/w")
	d := brokenAway(exe, args, dir, env, nil)
	if !d.Breakaway || !d.AllowBreakaway || d.Path != exe || d.Dir != dir || !slices.Equal(d.Args, args) || !slices.Equal(d.Env, env) {
		t.Errorf("started as %+v", d)
	}
}

// A detached start gives the process it started, whose output is in
// the log it was given, and which reads as gone once it has ended. From a
// Windows job that lets no program leave it, it starts nothing and says so.
//
// What it costs when this fails: skein job wait waits for ever on a run
// that died, or calls one that runs dead.
func TestADetachedRunsProcessIsFollowed(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := isolate.TempDir(t)
	log := filepath.Join(dir, "log")
	run, start, err := startDetached(exe, nil, dir, append(testkit.Clean(os.Environ()), endsAtOnce+"=1"), log)
	if errors.Is(err, gp.ErrNoBreakaway) { // these tests run in a Windows job that lets none leave, as skein job's slot does
		if run != nil || !strings.Contains(err.Error(), "run it without --detach") {
			t.Errorf("refused with process %v, saying %v", run, err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	pid := run.Pid()
	if pid <= 0 || pid == os.Getpid() {
		t.Errorf("its pid is %d", pid)
	}
	if _, err := os.Stat(log); err != nil {
		t.Errorf("its log: %v", err)
	}
	_, _ = run.Wait() // this test is its parent, and reaps it as init does a run whose starter has gone
	for end := time.Now().Add(time.Minute); Alive(pid, start) != spec.No; <-time.After(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("process %d ended, and reads %v", pid, Alive(pid, start))
		}
	}
}
