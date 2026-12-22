//go:build unix

package tmux

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// niceOf prints the nice of the process its last word names, 0 for perl's own.
const niceOf = `perl -e 'print getpriority(0, $ARGV[0])'`

// HoldJob gives each record the id of the command's tree as
// soon as the command runs, a tree whose leader leads the command's group,
// so skein job can write it into the slot for jobs.Stop; with no record it
// runs the same.
//
// What it costs when this fails: the slot records no tree, and a stop
// either refuses every run or goes back to a pattern.
func TestAHeldJobReportsTheTreeItLeads(t *testing.T) { //nolint:paralleltest // serial: HoldJob forwards the process's own interrupt and terminate, and reads jobLeft, which another test swaps
	var got, pgid int
	var err error
	code, runErr := HoldJob(context.Background(), io.Discard, []string{"sh", "-c", "sleep 0.2; exit 5"}, func(tree string) error {
		got = treeGroup(tree)
		pgid, err = syscall.Getpgid(got)
		return nil
	})
	if runErr != nil || code != 5 {
		t.Fatalf("exit %d, %v", code, runErr)
	}
	if got <= 1 || err != nil || pgid != got {
		t.Errorf("reported group %d, whose group is %d (%v): not the group the command leads", got, pgid, err)
	}
	if got == syscall.Getpgrp() {
		t.Errorf("reported the caller's own group %d", got)
	}
}

// A held job runs below the process that holds it, and what it starts
// runs there too, so a build or a test run never takes the CPU the
// Engine's answers and the agents' hooks need. A holder below nice 10 has
// the job strictly below it. A holder already at nice 10 or more (a
// runner's test process) is in the low band: go-proc's low start is the
// nice of the thread that starts the job plus 10, and that thread can be at
// 0 where the process's own is 10, so the job is held to
// no higher than the holder's nice, the same band, which is right.
//
// What it costs when this fails: a heavy run at the caller's own priority
// slows every hook while it runs.
//
// It asks perl, which both systems ship, and not ps: macOS runs no setuid
// program behind a job's signal block, where this test runs too.
func TestAHeldJobRunsBelowItsCaller(t *testing.T) { //nolint:paralleltest // serial: HoldJob forwards the process's own interrupt and terminate, and reads jobLeft, which another test swaps
	ni := func(pid string) int {
		out, err := exec.CommandContext(t.Context(), "sh", "-c", niceOf+` "$0"`, pid).Output() //nolint:gosec // reads the nice of this test's own process
		if err != nil {
			t.Fatalf("the nice of %s: %v", pid, err)
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(out)))
		if err != nil {
			t.Fatalf("nice %q: %v", out, err)
		}
		return n
	}
	file := filepath.Join(isolate.TempDir(t), "nice")
	code, err := HoldJob(context.Background(), io.Discard, []string{"sh", "-c", niceOf + " 0 > " + file + "; exit $?"})
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	got, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatalf("nice %q: %v", b, err)
	}
	own := ni(strconv.Itoa(os.Getpid()))
	if own < 10 && got <= own {
		t.Errorf("a job's grandchild runs at nice %d, the caller's is %d: it is not below it", got, own)
	}
	if own >= 10 && got < own {
		t.Errorf("a job's grandchild runs at nice %d, the caller's is %d, already in the low band: it is above it", got, own)
	}
}

// Where the system refuses to start a held job below skein's own priority,
// before anything ran, the job line says so and the command runs at skein's
// own; any other error is the command's and runs nothing twice.
//
// What it costs when this fails: the refusal is silent, or a run that never
// started is taken for the command's own failure.
func TestAHeldJobSaysWhenItRunsAtItsCallersPriority(t *testing.T) {
	t.Parallel()
	var seen []proc.Priority
	refuse := func(_ context.Context, f proc.Fore) (proc.ForeResult, error) {
		seen = append(seen, f.Priority)
		if f.Priority == proc.PriorityLow {
			return proc.ForeResult{}, fmt.Errorf("the helper: %w", proc.ErrNotHeld)
		}
		return proc.ForeResult{}, nil
	}
	var said strings.Builder
	if _, err := foreAtLow(t.Context(), &said, proc.Fore{Priority: proc.PriorityLow}, refuse); err != nil {
		t.Fatal(err)
	}
	if want := []proc.Priority{proc.PriorityLow, proc.PriorityNormal}; !slices.Equal(seen, want) {
		t.Errorf("started at %v, want %v", seen, want)
	}
	if !strings.Contains(said.String(), "does not start a command below skein's own priority") {
		t.Errorf("the job line says %q, which does not say it runs at skein's own priority", said.String())
	}
	seen, said = nil, strings.Builder{}
	boom := errors.New("boom")
	_, err := foreAtLow(t.Context(), &said, proc.Fore{Priority: proc.PriorityLow}, func(_ context.Context, f proc.Fore) (proc.ForeResult, error) {
		seen = append(seen, f.Priority)
		return proc.ForeResult{}, boom
	})
	if !errors.Is(err, boom) || len(seen) != 1 || said.Len() != 0 {
		t.Errorf("another error: started %v, said %q, err %v; want one start, no line, the error", seen, said.String(), err)
	}
}

// treeGroup is the process group a tree's id leads with, its leader's pid:
// 0 for an id that does not start with one.
func treeGroup(tree string) int {
	lead, _, _ := strings.Cut(tree, ".")
	n, _ := strconv.Atoi(lead)
	return n
}

// alive is whether any process of group is still running.
func alive(group int) bool { return syscall.Kill(-group, 0) == nil }

// holdEnv names the slot file the helper below locks before it runs its
// command through HoldJob, as skein job does; groupEnv, the file it writes
// the command's group to.
const (
	holdEnv  = "HOLDJOB_TEST_SLOT"
	groupEnv = "HOLDJOB_TEST_GROUP"
)

// TestHoldJobHelper is skein job, cut to its slot lock: it locks the
// slot file, then runs a sleeping command through HoldJob. It runs only as
// the child of the test below.
func TestHoldJobHelper(t *testing.T) { //nolint:paralleltest // serial: the child of TestAKilledSkeinJobFreesItsSlotAtOnce, alone in a process of its own
	slot := os.Getenv(holdEnv)
	if slot == "" {
		t.Skip("the child of TestAKilledSkeinJobFreesItsSlotAtOnce") //nolint:forbidigo // helper-child: outside the parent test there is nothing to run
	}
	l, err := lock.Take(slot, "") // skein job's slot, never inherited by the command
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Release() }()
	_, _ = HoldJob(context.Background(), io.Discard, []string{"sh", "-c", "sleep 30"}, func(tree string) error {
		return os.WriteFile(os.Getenv(groupEnv), []byte(strconv.Itoa(treeGroup(tree))), 0o600)
	})
}

// A skein job killed with SIGKILL while its command runs lets
// its slot go at once. The lock is skein job's alone; the command, in a
// group of its own, runs on but holds nothing.
//
// What it costs when this fails: the slot stays held for hours by an orphan
// the slot does not name, with every waiter behind it.
func TestAKilledSkeinJobFreesItsSlotAtOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	slot, groupFile := filepath.Join(dir, "slot-0"), filepath.Join(dir, "group")
	child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestHoldJobHelper$") //nolint:gosec // this test's own binary
	child.Env = append(testkit.Clean(os.Environ()), holdEnv+"="+slot, groupEnv+"="+groupFile)
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	var group int
	for end := time.Now().Add(30 * time.Second); group == 0; time.Sleep(20 * time.Millisecond) { //nolint:forbidigo // sleep-polls: waits on a real child process, which synctest can't hold
		if time.Now().After(end) {
			_ = child.Process.Kill()
			t.Fatal("the helper never ran its command")
		}
		if b, err := os.ReadFile(groupFile); err == nil && len(b) > 0 {
			group, _ = strconv.Atoi(string(b))
		}
	}
	if group <= 1 {
		t.Fatalf("the helper wrote group %d", group)
	}
	defer func() { _ = syscall.Kill(-group, syscall.SIGKILL) }()
	if err := child.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()
	if !alive(group) {
		t.Fatal("the command died with skein job: the test proves nothing")
	}
	l, err := lock.Take(slot, "")
	if err != nil {
		t.Errorf("the slot of a killed skein job is still held, by its command's group %d: %v", group, err)
	}
	_ = l.Release()
}

// A process the command left behind that ignores the
// terminate is killed once jobLeft has passed, and HoldJob says so, rather
// than holding the slot for as long as the process likes.
//
// What it costs when this fails: a test run's stray server, deaf to TERM,
// holds the heavy-test slot for hours with every waiter behind it.
func TestALeftoverThatIgnoresTheTerminateIsKilledAfterLeft(t *testing.T) { //nolint:paralleltest // serial: it swaps jobLeft
	was := jobLeft
	jobLeft = 300 * time.Millisecond
	t.Cleanup(func() { jobLeft = was })
	pidFile := filepath.Join(t.TempDir(), "pid")
	var said strings.Builder
	code, runErr := HoldJob(context.Background(), &said, []string{"sh", "-c", `sh -c 'trap "" TERM; echo $$ > ` + pidFile + `; exec sleep 30' & sleep 0.2; exit 0`})
	b, _ := os.ReadFile(pidFile)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid > 1 {
		defer func() { _ = syscall.Kill(pid, syscall.SIGKILL) }()
	}
	if code != 0 || runErr != nil {
		t.Errorf("exit %d, %v", code, runErr)
	}
	if pid <= 1 {
		t.Fatalf("the leftover wrote no pid: %q", b)
	}
	// The kill lands before HoldJob returns, but the leftover, now launchd's
	// or init's, is reaped a moment later: until then it answers signal 0
	// as a zombie, which at load reads as still running.
	tick, end := time.NewTicker(20*time.Millisecond), time.After(10*time.Second)
	defer tick.Stop()
	var err error
reaped:
	for err = syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH); err = syscall.Kill(pid, 0) {
		select {
		case <-tick.C:
		case <-end:
			break reaped
		}
	}
	if !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the leftover %d still runs 10s after HoldJob returned: %v", pid, err)
	}
	if !strings.Contains(said.String(), "processes it started still ran") {
		t.Errorf("HoldJob did not say it ended a leftover: %q", said.String())
	}
}
