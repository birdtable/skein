//go:build unix

package jobs

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"
	"golang.org/x/sys/unix"

	kspec "github.com/birdtable/skein/internal/kernel/spec"
)

// recordGroup writes group into h's slot as an older skein job did, a
// slot with no tree, which Stop refuses.
func recordGroup(h *Held, group int) error {
	h.holder.Group = group
	return h.s.Record(h.holder)
}

// The helper processes: the test binary run again as a run that holds a
// slot in its own process group, as skein job's command does, or as a
// decoy whose command line says the same words and holds nothing.
const helperEnv = "JOBS_STOP_HELPER" // kept by name in TestMain, as testkit.Main drops what it is not told to keep

// TestHelperRun is not a test: it is the helper, run only as a child of
// startHelper, which sets helperEnv.
func TestHelperRun(t *testing.T) {
	mode := os.Getenv(helperEnv)
	if mode == "" {
		t.Skip("the stop tests' helper process, run only by them")
	}
	if strings.HasPrefix(mode, "hold") { // skein job: hold the slot and run the command in a tree, recorded
		h, err := Acquire(context.Background(), Spec{Dir: os.Getenv("JOBS_STOP_DIR"), Slots: 1, Poll: 2 * time.Millisecond,
			Holder: Holder{Project: "acme", Agent: os.Getenv("JOBS_STOP_AGENT"), PID: os.Getpid(), Command: os.Getenv("JOBS_STOP_COMMAND")}})
		if err != nil {
			fmt.Println("acquire:", err) //nolint:forbidigo // helper-child: this test binary runs itself as the child
			os.Exit(1)                   //nolint:revive // helper-child: this test binary runs itself as the child
		}
		child := "quiet"
		if mode == "hold-stubborn" {
			child = "stubborn-quiet"
		}
		ready := commandReady()
		env := append(testkit.Clean(os.Environ()), helperEnv+"="+child)
		_, err = proc.Foreground(context.Background(), proc.Fore{Path: os.Args[0], Args: []string{"-test.run=^TestHelperRun$"}, Env: env,
			Started: func(id proc.TreeID) error {
				if err := h.RecordTree(string(id)); err != nil {
					return err
				}
				for end := time.Now().Add(30 * time.Second); ; time.Sleep(5 * time.Millisecond) { //nolint:forbidigo // sleep-polls: waits on a real process
					if _, err := os.Stat(ready); err == nil {
						break
					}
					if time.Now().After(end) {
						return errors.New("the command never said it was ready")
					}
				}
				fmt.Println("ready") //nolint:forbidigo // helper-child: this test binary runs itself as the child
				return nil
			}})
		_ = h.Release()
		if err != nil {
			fmt.Println("foreground:", err) //nolint:forbidigo // helper-child: this test binary runs itself as the child
		}
		os.Exit(0) //nolint:revive // helper-child: this test binary runs itself as the child
	}
	switch mode {
	case "tree": // skein job: hold the slot, run the command in a tree, record it
		h, err := Acquire(context.Background(), Spec{Dir: os.Getenv("JOBS_STOP_DIR"), Slots: 1, Poll: 2 * time.Millisecond,
			Holder: Holder{Project: "acme", Agent: os.Getenv("JOBS_STOP_AGENT"), PID: os.Getpid(), Command: os.Getenv("JOBS_STOP_COMMAND")}})
		if err != nil {
			fmt.Println("acquire:", err) //nolint:forbidigo // helper-child: this test binary runs itself as the child
			os.Exit(1)                   //nolint:revive // helper-child: this test binary runs itself as the child
		}
		env := append(testkit.Clean(os.Environ()), helperEnv+"=fork", "JOBS_STOP_PIDFILE="+os.Getenv("JOBS_STOP_PIDFILE"))
		_, err = proc.Foreground(context.Background(), proc.Fore{Path: os.Args[0], Args: []string{"-test.run=^TestHelperRun$"}, Env: env,
			Started: func(id proc.TreeID) error {
				if err := h.RecordTree(string(id)); err != nil {
					return err
				}
				fmt.Println("ready") //nolint:forbidigo // helper-child: this test binary runs itself as the child
				return nil
			}})
		_ = h.Release()
		if err != nil {
			fmt.Println("foreground:", err) //nolint:forbidigo // helper-child: this test binary runs itself as the child
		}
		os.Exit(0) //nolint:revive // helper-child: this test binary runs itself as the child
	case "fork": // the command: starts a child that leaves for a session of its own
		c := helperCmd("-test.run=^TestHelperRun$")
		c.Env = append(testkit.Clean(os.Environ()), helperEnv+"=setsid", "JOBS_STOP_PIDFILE="+os.Getenv("JOBS_STOP_PIDFILE"))
		if err := c.Run(); err != nil {
			os.Exit(1) //nolint:revive // helper-child: this test binary runs itself as the child
		}
		os.Exit(0) //nolint:revive // helper-child: this test binary runs itself as the child
	case "quiet", "stubborn-quiet": // the command: runs until its tree is ended, saying nothing
		if mode == "stubborn-quiet" {
			signal.Ignore(syscall.SIGTERM) //nolint:forbidigo // helper-child: a command that ignores the terminate, which the stop's kill after StopWait is for
		}
		// ready once its signals are as they will stay, so a stop never races the Ignore
		if err := os.WriteFile(commandReady(), nil, 0o600); err != nil {
			os.Exit(1) //nolint:revive // helper-child: this test binary runs itself as the child
		}
		time.Sleep(time.Hour) //nolint:forbidigo // helper-child: this test binary runs itself as the child
	case "setsid":
		if _, err := syscall.Setsid(); err != nil {
			os.Exit(2) //nolint:revive // helper-child: this test binary runs itself as the child
		}
		// written beside and renamed, so no reader ever sees part of the pid
		file := os.Getenv("JOBS_STOP_PIDFILE")
		if err := os.WriteFile(file+".part", []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
			os.Exit(3) //nolint:revive // helper-child: this test binary runs itself as the child
		}
		if err := os.Rename(file+".part", file); err != nil {
			os.Exit(4) //nolint:revive // helper-child: this test binary runs itself as the child
		}
		time.Sleep(time.Hour) //nolint:forbidigo // helper-child: this test binary runs itself as the child
	}
	fmt.Println("ready")  //nolint:forbidigo // helper-child: this test binary runs itself as the child
	time.Sleep(time.Hour) // until a signal ends it: select{} alone is a deadlock the runtime ends
}

// commandReady is the file a hold helper's command writes once its
// signals are set, in the helpers' JOBS_STOP_DIR.
func commandReady() string { return filepath.Join(os.Getenv("JOBS_STOP_DIR"), "command.ready") }

// helperCmd is the test binary run again with args: the one child start
// the helpers make, the run's and the command's.
func helperCmd(args ...string) *exec.Cmd {
	return exec.Command(os.Args[0], args...) //nolint:gosec,noctx // the test binary itself
}

// startHelper starts the helper as mode, the leader of its own process
// group, with the words of command on its command line, and waits for it
// to be ready. When the test ends the tree its slot in dir recorded is
// ended, a killed helper's too, and it is killed by its own group.
func startHelper(t *testing.T, mode, dir, agent, command string) *helper {
	t.Helper()
	c := helperCmd(append([]string{"-test.run=^TestHelperRun$", "--"}, strings.Fields(command)...)...)
	c.Env = append(testkit.Clean(os.Environ()), helperEnv+"="+mode, "JOBS_STOP_DIR="+dir, "JOBS_STOP_AGENT="+agent, "JOBS_STOP_COMMAND="+command,
		"JOBS_STOP_PIDFILE="+filepath.Join(dir, "setsid.pid"))
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	h := &helper{Cmd: c, done: make(chan struct{})}
	var tree string // its command's, read while it holds the slot: once the helper is killed no slot names it
	t.Cleanup(func() {
		if tree != "" {
			_, _ = proc.EndTreeID(proc.TreeID(tree), 0)
		}
		if running(h) {
			_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
		}
		_ = h.Wait()
	})
	ready := make(chan string, 1)
	go func() {
		s := bufio.NewScanner(out)
		s.Scan()
		ready <- s.Text()
		h.err = c.Wait() // after the read: Wait closes the pipe
		close(h.done)
	}()
	select {
	case line := <-ready:
		if line != "ready" {
			t.Fatalf("the %s helper: %q", mode, line)
		}
		if st, err := Read(dir, 1); err == nil {
			for _, held := range st.Holders {
				if held.PID == c.Process.Pid {
					tree = held.Tree
				}
			}
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("the %s helper did not start", mode)
	}
	return h
}

// helper is a helper process that has said it is ready, waited for from then on.
type helper struct {
	*exec.Cmd
	done chan struct{} // closed once it has exited and was reaped
	err  error         // what its exit gave, read once done is closed
}

// Wait waits for the helper to exit and says how it did, as often as asked.
func (h *helper) Wait() error {
	<-h.done
	return h.err
}

// running is whether the helper has not exited.
func running(h *helper) bool {
	select {
	case <-h.done:
		return false
	default:
		return true
	}
}

// marked is a command with a word no other process on the machine has, so
// that a stop that kills by pattern, as the drive makes it, reaches only
// this test's processes.
func marked() string {
	return fmt.Sprintf("npm test --skein-stop-test=%d-%d", os.Getpid(), time.Now().UnixNano())
}

// Stop ends the caller's own run by the tree recorded in its slot, and
// returns once the slot is free.
//
// What it costs when this fails: an agent that wants its gate gone has no
// way but pkill -f, which on 25 Oct ended other teams' gates with 143.
func TestStopEndsTheCallersOwnRunAndFreesTheSlot(t *testing.T) {
	dir := t.TempDir()
	run := startHelper(t, "hold", dir, "builder-2", marked())
	st, err := Read(dir, 1)
	if err != nil || len(st.Holders) != 1 || st.Holders[0].Tree == "" || st.Holders[0].Group != 0 || st.Holders[0].Agent != "builder-2" {
		t.Fatalf("the slot does not record the run's tree alone: %+v %v", st, err)
	}
	stopped, err := Stop(context.Background(), dir, 1, Owner{Project: "acme", Agent: "builder-2"})
	if err != nil || len(stopped) != 1 || stopped[0].Tree != st.Holders[0].Tree {
		t.Fatalf("stop: %+v %v", stopped, err)
	}
	if st, err := Read(dir, 1); err != nil || st.Free != 1 {
		t.Errorf("the slot is not free after the stop: %+v %v", st, err)
	}
	if err := run.Wait(); err != nil {
		t.Errorf("skein job did not end once its tree had: %v", err)
	}
}

// A run another agent holds is refused, naming whose it is, and
// nothing is signalled, though its command is the very same words.
//
// What it costs when this fails: builder-2's stop ends builder-3's gate,
// the 25 Oct night again by another road.
func TestStopRefusesANeighboursRunByName(t *testing.T) {
	dir := t.TempDir()
	cmd := marked()
	neighbour := startHelper(t, "hold", dir, "builder-3", cmd)
	stopped, err := Stop(context.Background(), dir, 1, Owner{Project: "acme", Agent: "builder-2"})
	if len(stopped) != 0 || !errors.Is(err, ErrNotYours) || !strings.Contains(err.Error(), "acme/builder-3") || !strings.Contains(err.Error(), cmd) {
		t.Errorf("builder-2 stopping builder-3's run: %+v %v", stopped, err)
	}
	time.Sleep(100 * time.Millisecond)
	if !running(neighbour) {
		t.Error("the neighbour's run was ended")
	}
	if st, _ := Read(dir, 1); st.Free != 0 {
		t.Errorf("the neighbour's slot was freed: %+v", st)
	}
	if _, err := Stop(context.Background(), dir, 1, Owner{}); !errors.Is(err, ErrNotYours) {
		t.Errorf("a person's terminal stopping an agent's run: %v", err)
	}
	if _, err := Stop(context.Background(), t.TempDir(), 1, Owner{Project: "acme", Agent: "builder-2"}); err == nil || !strings.Contains(err.Error(), "every one of 1 is free") {
		t.Errorf("no run at all: %v", err)
	}
}

// A holder Stop can't read, a run with no tree recorded and an older
// skein's slot that names a process group and no tree are each refused, and
// no tree is ended for any of them: skein ends a tree, never a group.
//
// What it costs when this fails: a stop guesses, and a terminate reaches
// every process (kill(-1)) or the agent's own shell.
func TestStopRefusesAnOwnerOrTreeItCannotRead(t *testing.T) { //nolint:paralleltest // serial: it swaps the endTree seam
	var ended []proc.TreeID
	was := endTree
	endTree = func(id proc.TreeID, _ time.Duration) (proc.TreeEnd, error) {
		ended = append(ended, id)
		return proc.TreeEnd{}, nil
	}
	t.Cleanup(func() { endTree = was })
	me := Owner{Project: "acme", Agent: "builder-2"}

	// a slot whose file is not a holder skein wrote
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := lock.Take(slotPath(dir, 0), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Release() })
	if err := os.WriteFile(slotPath(dir, 0), []byte("not json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Stop(context.Background(), dir, 1, me); !errors.Is(err, ErrUnreadOwner) {
		t.Errorf("an unread holder: %v", err)
	}

	// a run of mine whose tree was never recorded, then older skeins' slots that name a group alone
	for _, c := range []struct {
		group int
		says  string
	}{{0, "no tree is recorded"}, {1, "no tree is recorded"}, {-4242, "no tree is recorded"}, {4242, "recorded group 4242 and no tree"}, {syscall.Getpgrp(), "and no tree"}} {
		d := t.TempDir()
		h, err := Acquire(context.Background(), spec(d, 1, "builder-2", 0))
		if err != nil {
			t.Fatal(err)
		}
		if c.group != 0 {
			if err := recordGroup(h, c.group); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := Stop(context.Background(), d, 1, me); !errors.Is(err, ErrUnreadOwner) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("group %d: %v, want %q", c.group, err, c.says)
		}
		_ = h.Release()
	}
	h, err := Acquire(context.Background(), spec(t.TempDir(), 1, "builder-2", 0))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.RecordTree(""); err == nil {
		t.Error("an empty tree id was taken")
	}
	_ = h.Release()
	if err := h.RecordTree("4242.1"); err == nil {
		t.Error("RecordTree on a released slot was taken")
	}
	if len(ended) != 0 {
		t.Errorf("trees were ended: %v", ended)
	}
}

// A run whose tree ignores the terminate is killed after StopWait, no
// sooner, and Stop returns once the slot is free.
//
// What it costs when this fails: a stubborn run holds its slot after the
// stop, or is killed before it had its grace.
func TestStopKillsATreeThatIgnoresTheTerminateAfterStopWait(t *testing.T) { //nolint:paralleltest // serial: it sets StopWait
	was := StopWait
	StopWait = 300 * time.Millisecond
	t.Cleanup(func() { StopWait = was })
	dir := t.TempDir()
	run := startHelper(t, "hold-stubborn", dir, "builder-2", marked())
	if _, err := Stop(context.Background(), dir, 1, Owner{Project: "acme", Agent: "builder-2"}); err != nil {
		t.Errorf("a run that ignores the terminate: %v", err)
	}
	if st, err := Read(dir, 1); err != nil || st.Free != 1 {
		t.Errorf("the slot is not free after the stop: %+v %v", st, err)
	}
	_ = run.Wait()
}

// The stop reaches the run by its recorded tree alone. A process
// whose command line holds the run's very words, in a group of its own
// and holding no slot, is left running; stop.go runs no program and
// signals nothing itself, so no pkill: its one way to end a run is
// endTree, go-proc's EndTreeID.
//
// What it costs when this fails: the stop is pkill -f by another name.
func TestStopNeverMatchesByPattern(t *testing.T) {
	dir := t.TempDir()
	cmd := marked()
	run := startHelper(t, "hold", dir, "builder-2", cmd)
	decoy := startHelper(t, "decoy", dir, "builder-2", cmd)
	if _, err := Stop(context.Background(), dir, 1, Owner{Project: "acme", Agent: "builder-2"}); err != nil {
		t.Fatal(err)
	}
	_ = run.Wait()
	time.Sleep(100 * time.Millisecond)
	if !running(decoy) {
		t.Error("a process that only shares the run's command line was ended")
	}

	f, err := parser.ParseFile(token.NewFileSet(), "stop.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == "os/exec" || p == "os" || p == "syscall" || strings.HasPrefix(p, "golang.org/x/sys") {
			t.Errorf("stop.go imports %s: it runs, finds or signals no process itself", p)
		}
	}
	calls := 0
	ast.Inspect(f, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "endTree" {
				calls++
			}
		}
		return true
	})
	if calls != 1 {
		t.Errorf("stop.go ends a tree in %d places, want 1", calls)
	}
}

// Stop, from another process, ends the tree skein job
// recorded, a process that left the command's group and session for one
// of its own included, and returns once the slot is free.
//
// What it costs when this fails: a stopped run's test server, started in a
// session of its own, runs on after the stop and the next heavy run starts
// on top of it; or a stop signals only the command's group and leaves it.
func TestStopEndsTheRunsTreeAcrossSessions(t *testing.T) { //nolint:paralleltest // serial: Stop reads the endTree seam, which another test swaps
	dir := t.TempDir()
	run := startHelper(t, "tree", dir, "builder-2", marked())
	pidFile := filepath.Join(dir, "setsid.pid")
	var pid int
	for end := time.Now().Add(30 * time.Second); pid == 0; time.Sleep(10 * time.Millisecond) { //nolint:forbidigo // sleep-polls: waits on a real process, which synctest can't hold
		if time.Now().After(end) {
			t.Fatal("the run's grandchild never left for a session of its own")
		}
		b, _ := os.ReadFile(pidFile)
		// only a pid above 1: kill(-1) is every process of the user, and 1 is init
		if n, err := strconv.Atoi(string(b)); err == nil && n > 1 {
			pid = n
		}
	}
	if sid, err := unix.Getsid(pid); err != nil || sid != pid {
		t.Fatalf("the grandchild %d is in session %d (%v), not one of its own: the test proves nothing", pid, sid, err)
	}
	// registered only now that pid is known to be the grandchild's
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	st, err := Read(dir, 1)
	if err != nil || len(st.Holders) != 1 || st.Holders[0].Tree == "" || st.Holders[0].Group != 0 {
		t.Fatalf("the slot does not record the run's tree alone: %+v %v", st, err)
	}
	stopped, err := Stop(context.Background(), dir, 1, Owner{Project: "acme", Agent: "builder-2"})
	if err != nil || len(stopped) != 1 || stopped[0].Tree != st.Holders[0].Tree {
		t.Fatalf("stop: %+v %v", stopped, err)
	}
	if st, err := Read(dir, 1); err != nil || st.Free != 1 {
		t.Errorf("the slot is not free after the stop: %+v %v", st, err)
	}
	for end := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(10 * time.Millisecond) { //nolint:forbidigo // sleep-polls: waits on a real process, which synctest can't hold
		if time.Now().After(end) {
			t.Fatalf("the grandchild %d in a session of its own runs on after the stop", pid)
		}
	}
	_ = run.Wait()
}

// readsInTurn is a JobMachine whose Read says each status in turn, the last one
// again once they run out, and counts the reads.
type readsInTurn struct {
	kspec.JobMachine
	says  []Status
	reads int
}

func (r *readsInTurn) Read(string, int) (Status, error) {
	st := r.says[min(r.reads, len(r.says)-1)]
	r.reads++
	return st, nil
}

// Stop returns once the slot is free, never while it reads held by a
// holder with no note: go-files' Release removes the note before it
// unlocks, so the run Stop ended is unread for that moment, and Stop that
// took it as gone returned with the slot still locked. A new holder whose
// note has not landed is waited out too, until it says whose it is, and a
// holder that never does ends the wait at StopWait.
//
// What it costs when this fails: skein job stop returns, the next heavy
// run reads the slot taken and queues behind a run that has ended, and a
// test that reads the slot right after the stop fails under load.
func TestStopReturnsOnlyOnceTheSlotIsFree(t *testing.T) { //nolint:paralleltest // serial: it swaps the wired machine, the endTree seam and StopWait
	since := time.Date(2026, 12, 4, 6, 0, 0, 0, time.UTC)
	h := Holder{Slot: 0, Project: "acme", Agent: "builder-2", Command: "go test ./...", Tree: "tree-1", Since: since}
	unread := Holder{Slot: 0, Command: unreadCommand, Since: since}
	other := Holder{Slot: 0, Project: "acme", Agent: "hub", Command: "make check", Tree: "tree-2", Since: since.Add(time.Minute)}
	held := func(x Holder) Status { return Status{Holders: []Holder{x}, Waiting: []Holder{}} }
	free := Status{Holders: []Holder{}, Waiting: []Holder{}, Free: 1}

	wasEnd, wasWait, wasPoll := endTree, StopWait, stopPoll
	t.Cleanup(func() { endTree, StopWait, stopPoll = wasEnd, wasWait, wasPoll })
	endTree = func(proc.TreeID, time.Duration) (proc.TreeEnd, error) { return proc.TreeEnd{}, nil }
	StopWait, stopPoll = 300*time.Millisecond, time.Millisecond

	for _, c := range []struct {
		name  string
		says  []Status
		reads int  // the read Stop returns on
		fails bool // the wait runs out
	}{
		{"its own release, unread, then free", []Status{held(h), held(h), held(unread), held(unread), free}, 5, false},
		{"another run takes the slot, unread, then names itself", []Status{held(h), held(h), held(unread), held(other)}, 4, false},
		{"a holder that never names itself", []Status{held(h), held(h), held(unread)}, 0, true},
	} {
		r := &readsInTurn{says: c.says}
		unwire := kspec.RegisterJobMachine(r)
		_, err := Stop(t.Context(), "slots", 1, Owner{Project: "acme", Agent: "builder-2"})
		unwire()
		switch {
		case c.fails && err == nil:
			t.Errorf("%s: Stop returned with no error after %d reads, want the wait to run out", c.name, r.reads)
		case !c.fails && (err != nil || r.reads != c.reads):
			t.Errorf("%s: Stop returned after %d reads (%v), want after read %d", c.name, r.reads, err, c.reads)
		}
	}
}
