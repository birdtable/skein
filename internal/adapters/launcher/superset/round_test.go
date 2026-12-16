package superset

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A watch round at 17 agents, 10 running and 7 ended, as the Engine's
// worker runs it: one launcher reads every project's live sessions for the
// machine cap, another lists the project's and reads each one's state, and
// the next round, 5 s on, makes both again. Each round reads one snapshot
// and one list of the workspaces, and an ended session's terminals list runs once, in the round that first
// finds it ended, for its exit code; a session that ends later costs one
// more, in its round.
//
// What it costs when this fails: the worker starts a terminals list for
// every ended session each round, beside a snapshot and a workspaces list
// for each launcher, and a fleet of 17 holds one core and more on Superset
// alone; a person's send pays for two workspaces lists, about 270 ms.
func TestARoundReadsOneSnapshotAndAnEndedSessionsListOnce(t *testing.T) { //nolint:paralleltest // serial: fakeSuperset sets SKEIN_SUPERSET in the environment
	dir := fakeSuperset(t)
	ctx := context.Background()
	rec := isolate.TempDir(t)
	now := time.Date(2026, 12, 13, 21, 0, 0, 0, time.UTC)
	memo := &terminalMemory{now: func() time.Time { return now }}
	launcher := func() *Launcher {
		return &Launcher{Run: Exec, Records: rec, Env: func(string) string { return "" }, memo: memo}
	}
	end := func(h spec.Handle, code string) {
		terms, err := filepath.Glob(filepath.Join(dir, "ws", h.Key, "terms", "*"))
		if err != nil || len(terms) != 1 {
			t.Fatalf("%s's terminals: %v %v", h.Agent, terms, err)
		}
		if err := os.WriteFile(filepath.Join(terms[0], "dead"), []byte(code+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var hs []spec.Handle
	for i := 1; i <= 17; i++ {
		c := cmd
		c.Dir = fmt.Sprintf("/w/builder-%d", i)
		h, err := launcher().Start(ctx, "acme", fmt.Sprintf("builder-%d", i), c)
		if err != nil {
			t.Fatal(err)
		}
		hs = append(hs, h)
	}
	for _, h := range hs[10:] {
		end(h, "3")
	}
	round := func(r int) (held, gone int, ran string) {
		now = now.Add(5 * time.Second)
		before := calledSuperset(t, dir)
		if _, err := launcher().ListAll(ctx); err != nil {
			t.Fatal(err)
		}
		status := launcher()
		listed, err := status.List(ctx, "acme")
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range listed {
			hold, _, err := status.State(ctx, h)
			switch {
			case err != nil:
				t.Fatalf("round %d, %s: %v", r, h.Agent, err)
			case hold.Is == spec.HoldHeld:
				held++
			case hold.Is == spec.HoldGone && hold.Exit != nil && *hold.Exit == 3:
				gone++
			default:
				t.Errorf("round %d, %s: %v, exit %v", r, h.Agent, hold.Is, hold.Exit)
			}
		}
		ran = strings.TrimPrefix(calledSuperset(t, dir), before)
		t.Logf("round %d: %d held, %d ended: %d snapshot, %d terminals list, %d workspaces list, %d in all", r, held, gone,
			strings.Count(ran, "snapshot"), strings.Count(ran, "terminals list"), strings.Count(ran, "workspaces list"), strings.Count(ran, "\n"))
		return held, gone, ran
	}
	for r, want := range []struct{ held, gone, lists int }{{10, 7, 7}, {10, 7, 0}, {10, 7, 0}} {
		held, gone, ran := round(r + 1)
		if held != want.held || gone != want.gone {
			t.Errorf("round %d: %d held and %d ended, want %d and %d", r+1, held, gone, want.held, want.gone)
		}
		if n := strings.Count(ran, "snapshot"); n != 1 {
			t.Errorf("round %d: %d snapshots, want 1:\n%s", r+1, n, ran)
		}
		if n := strings.Count(ran, "workspaces list"); n != 1 {
			t.Errorf("round %d: %d workspaces lists, want 1, the machine's and the project's from one:\n%s", r+1, n, ran)
		}
		if n := strings.Count(ran, "terminals list"); n != want.lists {
			t.Errorf("round %d: %d terminals lists, want %d:\n%s", r+1, n, want.lists, ran)
		}
	}
	end(hs[0], "3")
	if held, gone, ran := round(4); held != 9 || gone != 8 || strings.Count(ran, "terminals list") != 1 {
		t.Errorf("a session that ended since: %d held, %d ended, want 9 and 8, and one terminals list:\n%s", held, gone, ran)
	}
}

// A terminal skein remembers as ended that a later snapshot lists again is
// held, and its answer is dropped: the snapshot is the word on what runs.
//
// What it costs when this fails: a session Superset runs reads as ended
// from a terminals list read once, and the plan starts it again beside
// itself.
func TestATerminalTheSnapshotListsAgainIsHeld(t *testing.T) { //nolint:paralleltest // serial: fakeSuperset sets SKEIN_SUPERSET in the environment
	dir := fakeSuperset(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 13, 21, 0, 0, 0, time.UTC)
	s := &Launcher{Run: Exec, Records: isolate.TempDir(t), Env: func(string) string { return "" },
		memo: &terminalMemory{now: func() time.Time { return now }}}
	h, err := s.Start(ctx, "acme", "builder-2", cmd)
	if err != nil {
		t.Fatal(err)
	}
	terms, err := filepath.Glob(filepath.Join(dir, "ws", h.Key, "terms", "*"))
	if err != nil || len(terms) != 1 {
		t.Fatalf("terminals: %v %v", terms, err)
	}
	dead := filepath.Join(terms[0], "dead")
	if err := os.WriteFile(dead, []byte("0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if hold, _, err := s.State(ctx, h); err != nil || hold.Is != spec.HoldGone {
		t.Fatalf("ended: %v %v", hold.Is, err)
	}
	if err := os.Remove(dead); err != nil {
		t.Fatal(err)
	}
	now = now.Add(seenFor)
	if hold, _, err := s.State(ctx, h); err != nil || hold.Is != spec.HoldHeld {
		t.Errorf("listed again: %v %v, want held", hold.Is, err)
	}
	if _, ok := s.mem().goneAnswer(h.Key, filepath.Base(terms[0])); ok {
		t.Error("the ended answer is kept for a terminal the snapshot lists")
	}
}

// The launchers Register's factory makes share one memory of the
// terminals: a round's plan and status each make one.
//
// What it costs when this fails: each launcher reads a snapshot of its own
// and every ended session's terminals list again, every round.
func TestRegistersLaunchersShareOneMemory(t *testing.T) {
	t.Parallel()
	var l spec.Launchers
	if err := Register(&l); err != nil {
		t.Fatal(err)
	}
	f, err := l.Factory(supersetProgram)
	if err != nil {
		t.Fatal(err)
	}
	a, b := f(spec.LauncherOptions{}).(*Launcher), f(spec.LauncherOptions{}).(*Launcher)
	if a.mem() != b.mem() {
		t.Error("two launchers of one factory keep two memories")
	}
}

// The readers share one list of the workspaces within seenFor, and a start
// in the process drops it: a List just after a Start lists the workspace
// the start made, and a List past seenFor asks again.
//
// What it costs when this fails: a plan that starts an agent then lists
// the project's sessions reads the list from before the start, misses the
// session it just made, and starts it again beside itself.
func TestAStartDropsTheKeptListOfWorkspaces(t *testing.T) { //nolint:paralleltest // serial: fakeSuperset sets SKEIN_SUPERSET in the environment
	dir := fakeSuperset(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	s := &Launcher{Run: Exec, Records: isolate.TempDir(t), Env: func(string) string { return "" },
		memo: &terminalMemory{now: func() time.Time { return now }}}
	first := cmd
	first.Dir = "/w/builder-1"
	if _, err := s.Start(ctx, "acme", "builder-1", first); err != nil {
		t.Fatal(err)
	}
	lists := func() int { return strings.Count(calledSuperset(t, dir), "workspaces list") }
	listed := func() []string {
		t.Helper()
		hs, err := s.List(ctx, "acme")
		if err != nil {
			t.Fatal(err)
		}
		var agents []string
		for _, h := range hs {
			agents = append(agents, h.Agent)
		}
		return agents
	}
	if got := listed(); strings.Join(got, " ") != "builder-1" {
		t.Fatalf("listed %q, want builder-1", got)
	}
	was := lists()
	if _, err := s.ListAll(ctx); err != nil {
		t.Fatal(err)
	}
	if n := lists() - was; n != 0 {
		t.Errorf("ListAll just after List asked %d workspaces lists, want the kept one", n)
	}
	c := cmd
	c.Dir = "/w/builder-2"
	if _, err := s.Start(ctx, "acme", "builder-2", c); err != nil {
		t.Fatal(err)
	}
	if got := listed(); strings.Join(got, " ") != "builder-1 builder-2" {
		t.Errorf("listed %q just after a start, want builder-1 builder-2", got)
	}
	was = lists()
	now = now.Add(seenFor)
	listed()
	if n := lists() - was; n != 1 {
		t.Errorf("a List past seenFor asked %d workspaces lists, want 1", n)
	}
}
