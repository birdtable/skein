package clitest

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// helperArgs is what follows -- on the test binary's own line: nothing in a
// run go test or a person started.
func helperArgs() []string {
	if i := slices.Index(os.Args, "--"); i >= 0 {
		return os.Args[i+1:]
	}
	return nil
}

// The program TestAKilledTestLeavesNothingItStarted's test starts: it writes
// its pid where it was told and stays.
func TestTheProgramAKilledTestStarted(t *testing.T) {
	t.Parallel()
	args := helperArgs()
	if len(args) != 2 || args[0] != "program" {
		return
	}
	if err := os.WriteFile(args[1]+".part", []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(args[1]+".part", args[1]); err != nil {
		t.Fatal(err)
	}
	<-time.After(2 * time.Minute)
}

// The test TestAKilledTestLeavesNothingItStarted kills: it starts a program
// as every test starts one, and stays.
func TestTheTestThatIsKilled(t *testing.T) {
	t.Parallel()
	args := helperArgs()
	if len(args) != 2 || args[0] != "test" {
		return
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	start(t, self, filepath.Dir(args[1]), testkit.Clean(os.Environ()),
		"-test.run=^TestTheProgramAKilledTestStarted$", "--", "program", args[1])
	<-time.After(2 * time.Minute)
}

// A test that is killed, as go test's time limit kills it, takes what it
// started with it: none of its cleanups run, so the system has to end them.
// The system ties them to the thread of control it knows, so on Linux and
// macOS a starter that execs itself ends these trees though its pid lives.
//
// What it costs when this fails: every timed-out test leaves its Engine and
// workers running for hours, each holding its memory.
func TestAKilledTestLeavesNothingItStarted(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	pidFile := filepath.Join(dir, "pid")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(filepath.Join(dir, "starter.out"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	starter, err := proc.Start(proc.Detached{
		Path: self, Args: []string{"-test.run=^TestTheTestThatIsKilled$", "--", "test", pidFile},
		Dir: dir, Env: testkit.Clean(os.Environ()), Output: out,
	})
	if err != nil {
		t.Fatalf("start the test to kill: %v", err)
	}
	t.Cleanup(func() { _ = proc.Stop(starter.ID) })
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	var pid int
	for by := time.Now().Add(30 * time.Second); pid == 0; <-tick.C {
		b, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		if pid == 0 && time.Now().After(by) {
			said, _ := os.ReadFile(out.Name())
			t.Fatalf("no pid within 30 s; the starter said:\n%s", said)
		}
	}
	born, err := proc.StartOf(pid)
	if err != nil {
		t.Fatalf("the program's start: %v", err)
	}
	// Only while the pid is still the program's: a freed one may be another's.
	t.Cleanup(func() {
		if now, err := proc.StartOf(pid); err == nil && now.Equal(born) {
			_, _ = proc.EndTree(pid, 5*time.Second)
		}
	})
	// The leader alone, as a kill ends it: nothing of its cleanups runs.
	if err := starter.Leader.Kill(); err != nil {
		t.Fatalf("kill the starter: %v", err)
	}
	for by := time.Now().Add(30 * time.Second); ; <-tick.C {
		now, err := proc.StartOf(pid)
		if err != nil || !now.Equal(born) {
			return
		}
		if time.Now().After(by) {
			t.Fatalf("the program %d still runs 30 s after its starter was killed", pid)
		}
	}
}
