package proc

import (
	"errors"
	"os/exec"
	"testing"
	"time"
)

// A process watched is told once, as it is killed; one that has ended, or
// whose pid another process has, is said to have ended as it is added.
//
// What it costs when this fails: an agent that crashed reads as running
// until the next round, or a live one reads as stopped.
func TestAWatchedProcessIsToldAsItEnds(t *testing.T) {
	t.Parallel()
	c := exec.CommandContext(t.Context(), "sleep", "30")
	if err := c.Start(); err != nil {
		t.Fatalf("start sleep, the process watched: %v", err)
	}
	pid := c.Process.Pid
	ended := false
	end := func() {
		if !ended {
			ended = true
			_ = c.Process.Kill()
			_ = c.Wait()
		}
	}
	defer end()
	w, err := WatchExits(t.Context())
	if errors.Is(err, errors.ErrUnsupported) {
		t.Skip("this system gives no notice:", err) //nolint:forbidigo // tests.admission.5: a system with no notice of an exit refuses the watch, and the round sees the ends there
	}
	if err != nil {
		t.Fatal(err)
	}
	start, err := Start(pid)
	if err != nil {
		t.Fatal(err)
	}
	if live, err := w.Add(pid, "Mon Jan  1 00:00:00 2001"); live || err != nil {
		t.Errorf("a pid another process has now: %v %v, want ended", live, err)
	}
	if live, err := w.Add(pid, start); !live || err != nil {
		t.Fatalf("a running process: %v %v, want watched", live, err)
	}
	select {
	case got := <-w.Exits():
		t.Fatalf("told of %d while it runs", got)
	case <-time.After(50 * time.Millisecond):
	}
	end()
	select {
	case got := <-w.Exits():
		if got != pid {
			t.Errorf("told of %d, want %d", got, pid)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("not told in 10 s that the process ended")
	}
	if live, err := w.Add(pid, start); live || err != nil {
		t.Errorf("a process that has ended: %v %v, want ended", live, err)
	}
}
