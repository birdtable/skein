//go:build unix

package jobs

import (
	"bufio"
	"context"
	"errors"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
)

// #3546: a slot held by another process is held here too, a holder killed
// with -9 frees it at once, and a waiter killed while it waits holds no
// place in the queue: the go-files lock is the process's, never a
// child's, and the ticket's lock dies with its waiter.
//
// What it costs when this fails: the cap holds only within one skein job,
// or a crash leaves the machine's slot held until a person clears it.
func TestTheCapHoldsAcrossProcesses(t *testing.T) { //nolint:paralleltest // serial: it kills its helpers' process groups and holds a 50ms deadline that a loaded run would miss
	dir := t.TempDir()
	holder := startHelper(t, "hold", dir, "builder-1", marked())
	soon, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := Acquire(soon, spec(dir, 1, "builder-2", 0)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("another process's slot was taken here: %v", err)
	}
	// a waiter in a process of its own, killed while it waits
	w := helperCmd("-test.run=^TestHelperRun$")
	w.Env = append(testkit.Clean(os.Environ()), helperEnv+"=hold", "JOBS_STOP_DIR="+dir, "JOBS_STOP_AGENT=waiter", "JOBS_STOP_COMMAND=npm test")
	w.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, _ := w.StdoutPipe()
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(-w.Process.Pid, syscall.SIGKILL); _ = w.Wait() })
	for i := 0; ; i++ {
		if st, _ := Read(dir, 1); len(st.Waiting) == 1 {
			break
		}
		if i > 3000 {
			t.Fatal("the waiter never queued")
		}
		time.Sleep(10 * time.Millisecond) //nolint:forbidigo // sleep-polls: a waiter's queue file signals nothing, and it is a real file
	}
	_ = syscall.Kill(-w.Process.Pid, syscall.SIGKILL)
	_ = w.Wait()
	go func() { _ = bufio.NewScanner(out).Scan() }()
	_ = syscall.Kill(-holder.Process.Pid, syscall.SIGKILL)
	_ = holder.Wait()
	got, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	h, err := Acquire(got, spec(dir, 1, "builder-2", 0))
	if err != nil {
		t.Fatalf("a killed holder's slot, or a killed waiter's place, still held: %v", err)
	}
	defer func() { _ = h.Release() }()
	if st, _ := Read(dir, 1); len(st.Waiting) != 0 || len(st.Holders) != 1 || st.Holders[0].Agent != "builder-2" {
		t.Errorf("after the kills: %+v", st)
	}
}
