package proc

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"
)

// A Linux hold is logind's idle inhibitor tied to the session's process,
// kept when one is already there, and unheld, never an error that stops the
// start, when the tool is missing, fails to start or is refused, as polkit
// refuses an ssh or headless session (R9). The real tool runs only on a
// Linux seat (#3458's systemd-inhibit --list line).
//
// What it costs when this fails: a Linux box sleeps under a running session,
// or a machine with no logind refuses every session start.
func TestALinuxHoldFailsOpenAndSaysWhy(t *testing.T) {
	t.Parallel()
	found := func(string) (string, error) { return "/usr/bin/systemd-inhibit", nil }
	var starts [][]string
	in := func(running bool, ended bool, code int, said string, err error) inhibitor {
		return inhibitor{lookPath: found, running: func([]string) (bool, error) { return running, nil },
			start: func(a []string) (started, error) {
				starts = append(starts, a)
				return started{ended: ended, code: code, said: said}, err
			}}
	}
	want := []string{"/usr/bin/systemd-inhibit", "--what=idle", "--who=skein", "--why=a skein session is working", "--mode=block", "tail", "--pid=4711", "-f", "/dev/null"}
	if got := holdAwake(4711, in(false, false, 0, "", nil)); got != AwakeHeld || len(starts) != 1 || !slices.Equal(starts[0], want) {
		t.Fatalf("a new hold: %q, started %q", got, starts)
	}
	if got := holdAwake(4711, in(true, false, 0, "", nil)); got != AwakeKept || len(starts) != 1 {
		t.Errorf("a hold already there: %q, %d starts", got, len(starts))
	}
	warned := inhibitor{lookPath: found, running: func([]string) (bool, error) { return false, nil },
		start: func([]string) (started, error) { return started{warn: errors.New("closing /proc: bad fd")}, nil }}
	if got := holdAwake(4711, warned); got != AwakeHeld+", with an error beside it: closing /proc: bad fd" {
		t.Errorf("a hold started with an error beside it: %q", got)
	}
	for name, c := range map[string]struct {
		in   inhibitor
		says string
	}{
		"missing": {inhibitor{lookPath: func(string) (string, error) { return "", errors.New("not found") }}, "no systemd-inhibit on this machine, so it may sleep"},
		"polkit":  {in(false, true, 1, "Failed to inhibit: Access denied", nil), "systemd-inhibit refused the hold (exit 1: Failed to inhibit: Access denied), so the machine may sleep"},
		"start":   {in(false, false, 0, "", errors.New("permission denied")), "did not start, so the machine may sleep while the session works: permission denied"},
	} {
		if got := holdAwake(4711, c.in); !strings.HasPrefix(got, "unheld: ") || !strings.Contains(got, c.says) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// The hold outlives the hook that started it even when it writes after the
// hook is gone: its output is a file, never a pipe that breaks as the hook
// ends and takes tail -f, and so the inhibitor, with it. A refusal's last
// line is still read back from that file, and the file is gone after.
//
// What it costs when this fails: the start event says held, and logind
// drops the hold a moment later, so the machine sleeps under the session.
func TestTheHoldOutlivesItsStartAndWritesWithoutABrokenPipe(t *testing.T) {
	t.Parallel()
	hold, err := filepath.Abs("testdata/hold")
	if err != nil {
		t.Fatal(err)
	}
	dir, marker := t.TempDir(), filepath.Join(t.TempDir(), "wrote")
	if st, err := inhibitStart(dir, []string{hold, marker}); st.ended || st.warn != nil || err != nil {
		t.Fatalf("a hold that runs on ended at once: %+v %v", st, err)
	}
	deadline, tick := time.After(5*time.Second), time.NewTicker(50*time.Millisecond)
	defer tick.Stop()
	for _, err := os.Stat(marker); err != nil; _, err = os.Stat(marker) {
		select {
		case <-deadline:
			t.Fatal("the hold died before it wrote its line: its output broke when its start returned")
		case <-tick.C:
		}
	}
	st, err := inhibitStart(dir, []string{hold, "refuse"})
	if !st.ended || st.code != 1 || st.said != "Failed to inhibit: Access denied" || err != nil {
		t.Errorf("a refusal: %+v, %v", st, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 0 {
		t.Errorf("the output files stayed: %v", left)
	}
}

// The session's process outlives HoldAwake: nothing in the hold signals the
// pid it is given, which reaches the hold only as tail's --pid, polled. The
// hold runs while that process does and ends only once it is ended. Here
// the stand-in for systemd-inhibit and tail is testdata/hold, handed the
// very args a real hold gets, and the session is a sleep in a session of
// its own, as the live check's was.
//
// What it costs when this fails: a session start ends the session it was
// asked to keep awake, or the hold outlives it and the machine never sleeps.
func TestTheSessionOutlivesItsHoldAndTheHoldEndsWithIt(t *testing.T) {
	t.Parallel()
	hold, err := filepath.Abs("testdata/hold")
	if err != nil {
		t.Fatal(err)
	}
	session, err := gp.Start(gp.Detached{Path: "/bin/sleep", Args: []string{"30"}})
	if err != nil || session.Leader == nil {
		t.Fatal(err)
	}
	pid := session.Leader.Pid()
	ended := make(chan struct{})
	go func() { _, _ = session.Leader.Wait(); close(ended) }()
	t.Cleanup(func() { _ = session.Leader.Kill() })
	dir := t.TempDir()
	in := inhibitor{lookPath: func(string) (string, error) { return hold, nil }, running: func([]string) (bool, error) { return false, nil },
		start: func(args []string) (started, error) { return inhibitStart(dir, args) }}
	if got := holdAwake(pid, in); got != AwakeHeld {
		t.Fatalf("HoldAwake(%d): %q", pid, got)
	}
	holds := func() bool {
		r, err := gp.Run(t.Context(), gp.Cmd{Path: pgrepPath, Args: []string{"-f", "testdata/hold .*--pid=" + strconv.Itoa(pid) + " "}, Timeout: time.Second, MaxOutput: 64 << 10})
		return err == nil && r.Code == 0
	}
	select {
	case <-ended:
		t.Fatal("the session ended within 3 s of its hold's start")
	case <-time.After(3 * time.Second):
	}
	if !holds() {
		t.Fatal("the hold is gone while its session runs")
	}
	if err := session.Leader.Kill(); err != nil {
		t.Fatal(err)
	}
	<-ended
	deadline, tick := time.After(5*time.Second), time.NewTicker(50*time.Millisecond)
	defer tick.Stop()
	for holds() {
		select {
		case <-deadline:
			t.Fatal("the hold outlived its session")
		case <-tick.C:
		}
	}
}
