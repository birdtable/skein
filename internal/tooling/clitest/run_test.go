package clitest

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-files/confine"
	"github.com/birdtable/go-files/filestest"
	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A-14 (#3528): a planted binary that starts a child and hangs is ended at
// its run's deadline, and leaves no process: the child is ended with it, and
// the error names the time it was given.
//
// What it costs when this fails: a hung skein outlives its test, holding the
// test's folder and the CPU, until go test's own timeout ends the whole
// package with no name on it.
func TestAHungBinaryIsEndedAtItsDeadlineAndLeavesNoProcess(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// The child holds the fifo open for writing while it lives, and says so
	// once it has it. The read end is opened first, without waiting for a
	// writer; Go's poller then parks each read until bytes come, and the
	// read ends, at EOF, once no writer is left.
	fifo := filepath.Join(dir, "child")
	filestest.Pipe(t, fifo, 0o600)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	f, err := confine.OpenNoWait(root, "child", os.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	hung := filepath.Join(dir, "skein")
	isolate.WriteProgram(t, hung, []byte("#!/bin/sh\n{ echo up >&3; exec sleep 60; } 3>"+fifo+" &\nwait\n"), 0o700)
	var late <-chan time.Time // a second before the test's own deadline
	end, bounded := t.Deadline()
	if bounded {
		late = time.After(time.Until(end) - time.Second)
	}
	// A loaded machine can reach the run's deadline before the child is up,
	// which proves nothing, so the run is made again with twice the time.
	for timeout := 500 * time.Millisecond; ; timeout *= 2 {
		_, err := run(t.Context(), proc.Cmd{Path: hung, Args: []string{"view"}, Dir: dir, Env: testkit.Clean(os.Environ()), Timeout: timeout})
		if want := "it ran past " + timeout.String() + ", so it was ended with every process it started"; err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("a hung binary: %v", err)
		}
		var said []byte
		gone := make(chan error, 1)
		go func() {
			var err error
			said, err = io.ReadAll(f)
			gone <- err
		}()
		select {
		case err := <-gone:
			if err != nil {
				t.Fatalf("the child's fifo: %v", err)
			}
		case <-late:
			t.Fatal("the hung binary's child outlived its run: it still holds its fifo")
		}
		if len(said) > 0 {
			return
		}
		if bounded && time.Until(end) < 4*timeout {
			t.Fatalf("the child was never up within a run of %s", timeout)
		}
	}
}

// A-14 (#3528): a run keeps the binary's two streams apart and its exit code,
// and one that leaves a process running when it exits says so, the process
// ended with it.
//
// What it costs when this fails: a test reads stderr's refusal as stdout, or
// a leaked process goes unnamed.
func TestARunKeepsItsStreamsItsCodeAndNamesWhatItLeft(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	bin := filepath.Join(dir, "skein")
	isolate.WriteProgram(t, bin, []byte("#!/bin/sh\necho out\necho err >&2\nsleep 60 &\nexit 3\n"), 0o700)
	r, err := run(t.Context(), proc.Cmd{Path: bin, Dir: dir, Env: testkit.Clean(os.Environ()), Timeout: 10 * time.Second})
	if err != nil || r.Stdout != "out\n" || r.Stderr != "err\n" || r.Code != 3 || !r.left {
		t.Errorf("%+v %v", r, err)
	}
}

// #3609: a program written by isolate.WriteProgram runs at once, however many
// processes the test binary is starting beside it. ETXTBSY is Linux's, so
// on macOS this passes either way; e2e runs it on the Linux box.
//
// What it costs when this fails: a run test fails once in 20 on Linux with
// "fork/exec ... text file busy", by which goroutine forked when.
func TestAWrittenProgramRunsWhileOthersFork(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				_, _ = run(t.Context(), proc.Cmd{Path: "/bin/sh", Args: []string{"-c", ":"}, Dir: dir, Env: testkit.Clean(os.Environ()), Timeout: 10 * time.Second})
			}
		})
	}
	defer wg.Wait()
	defer close(stop)
	for i := range 40 {
		bin := filepath.Join(dir, "skein-"+string(rune('a'+i%26))+string(rune('0'+i/26)))
		isolate.WriteProgram(t, bin, []byte("#!/bin/sh\nexit 0\n"), 0o700)
		if r, err := run(t.Context(), proc.Cmd{Path: bin, Dir: dir, Env: testkit.Clean(os.Environ()), Timeout: 10 * time.Second}); err != nil || r.Code != 0 {
			t.Fatalf("run %d of a program just written: %+v %v", i, r, err)
		}
	}
}
