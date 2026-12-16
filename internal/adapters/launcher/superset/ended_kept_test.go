package superset

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A command runs in a process of its own: its launcher shares no memory
// with the last one's. A terminal one process read as ended, with its exit
// code, is answered from the agent's record in the next, which asks
// Superset for its snapshot alone and never for the workspace's terminals.
//
// What it costs when this fails: every send and up asks Superset for the
// terminals of each stopped agent's workspace, 19 calls and 2.6 s on a
// fleet of 58.
func TestAnEndedTerminalIsReadOnceAcrossProcesses(t *testing.T) { //nolint:paralleltest // serial: fakeSuperset sets SKEIN_SUPERSET in the environment
	dir := fakeSuperset(t)
	ctx := context.Background()
	rec := isolate.TempDir(t)
	process := func() *Launcher { // a launcher of a process of its own: a memory of its own
		return &Launcher{Run: Exec, Records: rec, Env: func(string) string { return "" }}
	}
	c := cmd
	c.Dir = "/w/builder-1"
	h, err := process().Start(ctx, "acme", "builder-1", c)
	if err != nil {
		t.Fatal(err)
	}
	terms, err := filepath.Glob(filepath.Join(dir, "ws", h.Key, "terms", "*"))
	if err != nil || len(terms) != 1 {
		t.Fatalf("builder-1's terminals: %v %v", terms, err)
	}
	if err := os.WriteFile(filepath.Join(terms[0], "dead"), []byte("3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	read := func(n int) int {
		before := calledSuperset(t, dir)
		l := process()
		listed, err := l.List(ctx, "acme")
		if err != nil || len(listed) != 1 {
			t.Fatalf("process %d's list: %v %v", n, listed, err)
		}
		hold, _, err := l.State(ctx, listed[0])
		if err != nil || hold.Is != spec.HoldGone || hold.Exit == nil || *hold.Exit != 3 {
			t.Fatalf("process %d: %v, exit %v, %v", n, hold.Is, hold.Exit, err)
		}
		return strings.Count(strings.TrimPrefix(calledSuperset(t, dir), before), "terminals list")
	}
	if n := read(1); n != 1 {
		t.Errorf("the first process asked for the terminals %d times, want once", n)
	}
	for p := 2; p <= 3; p++ {
		if n := read(p); n != 0 {
			t.Errorf("process %d asked for the terminals %d times, want none: the first read it ended", p, n)
		}
	}
}

// Superset 2 lists a workspace's live terminals alone: an ended terminal is
// not in its list, and reads as gone with no exit code. That answer is kept
// on the agent's record too, so the next process asks for the workspace's
// terminals no more; and a start that follows writes its own terminal,
// which reads as held, never as the old one's end.
//
// What it costs when this fails: every send and up asks Superset for each
// stopped agent's terminals, as on the four-fleet machine, where 19 of them
// took 2.9 s of a send's 3.7 s.
func TestATerminalListedNoMoreIsReadOnceAcrossProcesses(t *testing.T) { //nolint:paralleltest // serial: fakeSuperset sets SKEIN_SUPERSET in the environment
	dir := fakeSuperset(t)
	ctx := context.Background()
	rec := isolate.TempDir(t)
	process := func() *Launcher {
		return &Launcher{Run: Exec, Records: rec, Env: func(string) string { return "" }}
	}
	c := cmd
	c.Dir = "/w/builder-1"
	h, err := process().Start(ctx, "acme", "builder-1", c)
	if err != nil {
		t.Fatal(err)
	}
	terms, err := filepath.Glob(filepath.Join(dir, "ws", h.Key, "terms", "*"))
	if err != nil || len(terms) != 1 {
		t.Fatalf("builder-1's terminals: %v %v", terms, err)
	}
	if err := os.RemoveAll(terms[0]); err != nil { // ended, and listed no more
		t.Fatal(err)
	}
	read := func(n int) (spec.Holding, int) {
		before := calledSuperset(t, dir)
		l := process()
		listed, err := l.List(ctx, "acme")
		if err != nil || len(listed) != 1 {
			t.Fatalf("process %d's list: %v %v", n, listed, err)
		}
		hold, _, err := l.State(ctx, listed[0])
		if err != nil {
			t.Fatalf("process %d: %v", n, err)
		}
		return hold, strings.Count(strings.TrimPrefix(calledSuperset(t, dir), before), "terminals list")
	}
	for p, want := range []int{1, 0, 0} {
		hold, n := read(p + 1)
		if hold.Is != spec.HoldGone || hold.Exit != nil {
			t.Errorf("process %d: %v, exit %v, want gone with no exit code", p+1, hold.Is, hold.Exit)
		}
		if n != want {
			t.Errorf("process %d asked for the terminals %d times, want %d", p+1, n, want)
		}
	}
	if _, err := process().Start(ctx, "acme", "builder-1", c); err != nil {
		t.Fatal(err)
	}
	if hold, _ := read(4); hold.Is != spec.HoldHeld {
		t.Errorf("after a new start: %v, want held: the kept end was the old terminal's", hold.Is)
	}
}
