package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// waits is the argument that makes TestAChildThatWaits a process that runs
// until it is ended or its input is.
const waits = "wait-for-the-end"

// noProcess is a pid save takes that no system gives a process.
const noProcess = "2147483644"

// TestAChildThatWaits is no test: it is the process the tests here save and stop.
func TestAChildThatWaits(*testing.T) {
	if slices.Contains(os.Args, waits) {
		_, _ = io.Copy(io.Discard, os.Stdin) // it ends with its input, so with the test that started it
	}
}

// child is a process of the test's own, the only kind these tests name to livedown.
type child struct {
	pid   string
	in    io.Closer
	ended chan error // what its Wait gave, once
}

func start(t *testing.T) child {
	t.Helper()
	c := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestAChildThatWaits$", waits) //nolint:gosec // the test binary itself
	c.Env = testkit.Clean(os.Environ())
	in, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	ended, reaped := make(chan error, 1), make(chan struct{})
	go func() { ended <- c.Wait(); close(reaped) }()
	t.Cleanup(func() { _ = in.Close(); _ = c.Process.Kill(); <-reaped })
	return child{pid: strconv.Itoa(c.Process.Pid), in: in, ended: ended}
}

// end is how the child ended, waited for.
func (c child) end(t *testing.T) error {
	t.Helper()
	select {
	case err := <-c.ended:
		return err
	case <-time.After(30 * time.Second):
		t.Fatalf("the child %s still runs", c.pid)
		return nil
	}
}

// leftAlone fails unless the child runs on until the test ends its input: it exits 0 then, and one
// that was ended does not.
func (c child) leftAlone(t *testing.T) {
	t.Helper()
	_ = c.in.Close()
	if err := c.end(t); err != nil {
		t.Errorf("the child %s was ended: %v", c.pid, err)
	}
}

// livedown runs the command's line, and gives its exit and all it said.
func livedown(args ...string) (code int, said string) {
	var b strings.Builder
	code = run(args, &b, &b)
	return code, b.String()
}

func gone(t *testing.T, file string) {
	t.Helper()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("%s is there: %v", file, err)
	}
}

// Each process save noted is ended by stop, and the file goes; one that ended by itself first is
// said to have, and is no error.
//
// What it costs when this fails: a live check leaves its Engine and its sessions running, and the
// next check on the machine meets them.
func TestStopEndsWhatSaveNotedAndRemovesTheFile(t *testing.T) {
	t.Parallel()
	file := filepath.Join(isolate.TempDir(t), "pids")
	one, two, over := start(t), start(t), start(t)
	if code, said := livedown("save", file, one.pid, over.pid); code != 0 || said != "" {
		t.Fatalf("save: exit %d: %s", code, said)
	}
	if code, said := livedown("save", file, two.pid); code != 0 || said != "" {
		t.Fatalf("a second save to the file: exit %d: %s", code, said)
	}
	over.leftAlone(t)
	code, said := livedown("stop", file)
	if code != 0 {
		t.Fatalf("stop: exit %d: %s", code, said)
	}
	for _, c := range []child{one, two} {
		if !strings.Contains(said, "live-down: "+c.pid+" was stopped\n") {
			t.Errorf("stop does not say %s was stopped: %s", c.pid, said)
		}
		if err := c.end(t); err == nil {
			t.Errorf("the child %s ended by itself, not by stop", c.pid)
		}
	}
	if strings.Contains(said, over.pid+" was stopped") {
		t.Errorf("a process that had ended is said to be stopped: %s", said)
	}
	gone(t, file)
}

// another is a start that is not when, the one save wrote, in its own shape: a count of clock ticks
// or a time.
func another(t *testing.T, when string) string {
	t.Helper()
	if n, err := strconv.ParseUint(when, 10, 64); err == nil {
		return strconv.FormatUint(n+1, 10)
	}
	at, ok := proc.When(when)
	if !ok {
		t.Fatalf("the saved start %q is neither ticks nor a time", when)
	}
	return at.Add(-time.Hour).UTC().Format(spec.ProcStartLayout)
}

// A pid whose process started at another time than the one saved is another's now, and stop leaves
// it alone, says so, and is done with the file.
//
// What it costs when this fails: a pid the machine gave to another program since is ended, with all
// that program started.
func TestStopLeavesAPidThatIsAnotherProcessNow(t *testing.T) {
	t.Parallel()
	file := filepath.Join(isolate.TempDir(t), "pids")
	c := start(t)
	if code, said := livedown("save", file, c.pid); code != 0 {
		t.Fatalf("save: exit %d: %s", code, said)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	pid, when, ok := strings.Cut(strings.TrimSpace(string(b)), "\t")
	if !ok || pid != c.pid {
		t.Fatalf("save wrote %q for %s", b, c.pid)
	}
	if err := os.WriteFile(file, []byte(pid+"\t"+another(t, when)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, said := livedown("stop", file); code != 0 || said != "live-down: "+c.pid+" is another process now; left alone\n" {
		t.Errorf("stop: exit %d: %s", code, said)
	}
	c.leftAlone(t)
	gone(t, file)
}

// A file with a line that is not a pid and its start ends nothing, the good line beside it
// included, and is kept.
func TestStopEndsNothingFromAFileItCannotReadWhole(t *testing.T) {
	t.Parallel()
	file := filepath.Join(isolate.TempDir(t), "pids")
	c := start(t)
	if code, said := livedown("save", file, c.pid); code != 0 {
		t.Fatalf("save: exit %d: %s", code, said)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(b, "skein\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, said := livedown("stop", file); code != 1 || !strings.Contains(said, "nothing was ended") {
		t.Errorf("stop: exit %d: %s", code, said)
	}
	c.leftAlone(t)
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the file it could not read is not kept: %v", err)
	}
}

// save takes numbers of processes that run, all of them or none: a name is a wrong line, exit 2, a
// pid no process has is exit 1, and neither writes the good pid beside it.
//
// What it costs when this fails: a check saves half of what it started, or a name reaches the stop.
func TestSaveRefusesANameAndAPidThatIsNotThereAndWritesNothing(t *testing.T) {
	t.Parallel()
	c := start(t)
	for _, tc := range []struct {
		bad, says string
		code      int
	}{
		{"skein", "'skein' is not a pid", 2},
		{"-1", "'-1' is not a pid", 2},
		{noProcess, "no process " + noProcess + " to save", 1},
	} {
		file := filepath.Join(isolate.TempDir(t), "pids")
		if code, said := livedown("save", file, c.pid, tc.bad); code != tc.code || !strings.Contains(said, tc.says) {
			t.Errorf("save %s: exit %d, want %d saying %q: %s", tc.bad, code, tc.code, tc.says, said)
		}
		gone(t, file)
	}
	c.leftAlone(t)
}

// A line livedown does not take is exit 2 with its usage; a stop of a file nobody saved is exit 1.
func TestAWrongLineIsExitTwo(t *testing.T) {
	t.Parallel()
	file := filepath.Join(isolate.TempDir(t), "pids")
	for _, args := range [][]string{nil, {"save"}, {"save", file}, {"stop"}, {"stop", file, "1"}, {"kill", file}} {
		if code, said := livedown(args...); code != 2 || !strings.Contains(said, "usage: scripts/live-down") {
			t.Errorf("%q: exit %d, want 2 and the usage: %s", args, code, said)
		}
	}
	if code, said := livedown("stop", file); code != 1 || !strings.Contains(said, "nothing was saved") {
		t.Errorf("stop of no file: exit %d: %s", code, said)
	}
	gone(t, file)
}
