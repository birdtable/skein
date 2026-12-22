package proc

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"

	goproc "github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// waits is the argument that makes TestAChildThatWaits a process that runs
// until it is killed or its input ends.
const waits = "wait-for-the-end"

// TestAChildThatWaits is no test: it is the process the tests here watch.
func TestAChildThatWaits(*testing.T) {
	if slices.Contains(os.Args, waits) {
		_, _ = io.WriteString(os.Stdout, waits+"\n") //nolint:forbidigo // its own stdout, which child reads
		_, _ = io.Copy(io.Discard, os.Stdin)         // it ends with its input
	}
}

// child is a process of the test's own, and its start as a record writes it.
func child(t *testing.T) (c *exec.Cmd, start string) {
	t.Helper()
	c = exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestAChildThatWaits$", waits) //nolint:gosec // the test binary itself
	c.Env = testkit.Clean(os.Environ())
	in, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close(); _ = c.Process.Kill(); _ = c.Wait() })
	if line, err := bufio.NewReader(out).ReadString('\n'); line != waits+"\n" {
		t.Fatalf("the child is not waiting: %q, %v", line, err)
	}
	if start, err = Start(c.Process.Pid); err != nil {
		t.Fatal(err)
	}
	return c, start
}

// A process watched twice and then killed is told of once, by its pid and
// the start it was watched by, and nothing is told while it runs.
//
// What it costs when this fails: an agent that crashes is found by the
// safety round, minutes later, or one that still runs is read as ended.
func TestAKilledProcessIsToldOfOnce(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	w, err := WatchExits(ctx)
	if err != nil {
		t.Fatal(err)
	}
	c, start := child(t)
	for range 2 {
		if runs, err := w.Watch(c.Process.Pid, start); err != nil || !runs {
			t.Fatalf("a process that runs: %v %v", runs, err)
		}
	}
	select {
	case e := <-w.Exits():
		t.Fatalf("told of %+v, which still runs", e)
	case <-time.After(200 * time.Millisecond):
	}
	if err := c.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-w.Exits():
		if want := (spec.ProcExit{PID: c.Process.Pid, Start: start}); e != want {
			t.Errorf("told of %+v, want %+v", e, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a killed process was not told of")
	}
	cancel()
	for e := range w.Exits() {
		t.Errorf("told again: %+v", e)
	}
}

// A pid another process has now, and one no process has, is the end of the
// process meant, said at once and never watched; a start nobody recorded is
// refused, since the pid alone names no process.
//
// What it costs when this fails: an agent whose pid was given to another
// program is held as running until that program ends.
func TestAProcessThatIsNoLongerTheOneMeantIsNotWatched(t *testing.T) {
	t.Parallel()
	w, err := WatchExits(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	c, start := child(t)
	other := "Mon Jan  2 15:04:05 2006"
	if spec.SameProcStart(start, "1") || start == other {
		t.Fatalf("the child started at %q, which the test takes for another's", start)
	}
	if runs, err := w.Watch(c.Process.Pid, other); err != nil || runs {
		t.Errorf("a pid given again: runs %v, %v; want ended", runs, err)
	}
	if runs, err := w.Watch(c.Process.Pid, ""); err == nil || runs {
		t.Errorf("no start recorded: runs %v with no error", runs)
	}
	if err := c.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = c.Wait() // killed
	if runs, err := w.Watch(c.Process.Pid, start); err != nil || runs {
		t.Errorf("a process gone: runs %v, %v; want ended", runs, err)
	}
	select {
	case e := <-w.Exits():
		t.Errorf("told of %+v, which was not watched", e)
	case <-time.After(200 * time.Millisecond):
	}
}

// plantedWatcher is go-proc's watcher as a test ends processes in it.
type plantedWatcher struct {
	out chan goproc.Exit
	err error
}

func (p *plantedWatcher) AddBorn(int, goproc.Born) error { return nil }
func (p *plantedWatcher) Exits() <-chan goproc.Exit      { return p.out }
func (p *plantedWatcher) Err() error                     { return p.err }

// A pid given again while the end of the process that had it first is still
// on its way names each by its own start: the first end is told as the
// first process's, and the second's, later, as its own.
//
// What it costs when this fails: an agent started again on a reused pid is
// told as ended when its old process was, and its own crash is nobody's,
// found by the safety round.
func TestAPidGivenAgainIsToldAsEachProcess(t *testing.T) {
	t.Parallel()
	const pid = 77
	first, err := goproc.StartOf(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	// a record's start is to the second on some systems, so the second
	// process is one that started in another
	var second goproc.Born
	for end := time.Now().Add(10 * time.Second); FormatStart(second) == "" || FormatStart(second) == FormatStart(first); time.Sleep(50 * time.Millisecond) { //nolint:forbidigo // sleep-polls: waits on the clock's next second, for a real process started in it
		if time.Now().After(end) {
			t.Fatal("no process started in another second")
		}
		c, _ := child(t)
		if second, err = goproc.StartOf(c.Process.Pid); err != nil {
			t.Fatal(err)
		}
	}
	p := &plantedWatcher{out: make(chan goproc.Exit)}
	now := first
	w := passing(t.Context(), p, func(int) (goproc.Born, error) { return now, nil })
	for _, b := range []goproc.Born{first, second} {
		now = b
		if runs, err := w.Watch(pid, FormatStart(b)); err != nil || !runs {
			t.Fatalf("watching the process of %s: %v %v", FormatStart(b), runs, err)
		}
	}
	for _, b := range []goproc.Born{first, second} {
		p.out <- goproc.Exit{PID: pid, Born: b}
		if got, want := <-w.Exits(), (spec.ProcExit{PID: pid, Start: FormatStart(b)}); got != want {
			t.Errorf("told of %+v, want %+v", got, want)
		}
	}
}
