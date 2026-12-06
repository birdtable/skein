package proc

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	gp "github.com/birdtable/go-proc/proc"
)

// inhibit is logind's own hold tool.
const inhibit = "systemd-inhibit"

// An inhibitor is what a Linux hold reads and runs: the tool's path, whether
// a hold is already there, and a start.
type inhibitor struct {
	lookPath func(string) (string, error)
	running  func(args []string) (bool, error)
	start    func(args []string) (started, error)
}

// started is what a start saw: whether the tool ended within its window, as
// a refusal does, with its exit code and last word, and, for a hold left
// running, an error go-proc returned beside it (on Linux, a failed close of
// the proc mount it checked).
type started struct {
	ended bool
	code  int
	said  string
	warn  error
}

// holdAwake keeps a Linux machine from idle sleep while the process pid
// runs, through systemd-inhibit, and says what it did, as the Mac's
// HoldAwake does. It fails open (R9): with no systemd-inhibit, or a hold
// logind or polkit refuses (an ssh or headless session, no logind), the
// start goes on, and the session start's event says the machine may sleep.
func holdAwake(pid int, in inhibitor) string {
	prog, err := in.lookPath(inhibit)
	if err != nil {
		return "unheld: no " + inhibit + " on this machine, so it may sleep while the session works"
	}
	args := inhibitArgs(prog, pid)
	switch there, err := in.running(args); {
	case err != nil:
		return unlooked(err)
	case there:
		return AwakeKept
	}
	st, err := in.start(args)
	switch {
	case err != nil:
		return "unheld: " + inhibit + " did not start, so the machine may sleep while the session works: " + err.Error()
	case st.ended:
		return fmt.Sprintf("unheld: %s refused the hold (exit %d: %s), so the machine may sleep while the session works", inhibit, st.code, st.said)
	case st.warn != nil:
		return AwakeHeld + ", with an error beside it: " + st.warn.Error()
	}
	return AwakeHeld
}

// inhibitArgs is the hold for the session whose process is pid: logind's
// idle inhibitor, held by a tail that ends when that process exits, as
// caffeinate's -w does on a Mac. A park, a stop or a crash ends the
// session's process, so the hold needs no release of its own.
func inhibitArgs(prog string, pid int) []string {
	return []string{prog, "--what=idle", "--who=skein", "--why=a skein session is working", "--mode=block",
		"tail", "--pid=" + strconv.Itoa(pid), "-f", "/dev/null"}
}

// inhibitWindow is how long a new hold has to be refused: logind and
// polkit answer at once, so a tool still running after it holds.
const inhibitWindow = 500 * time.Millisecond

// inhibitStart starts the hold detached, in a tree of its own, so the
// hook's exit, or its timeout, leaves it running, and waits inhibitWindow
// for a refusal, whose last line it reads. The hold writes to a file in
// dir, removed once read, never to a pipe: a pipe breaks when this hook
// ends, and tail -f, which holds the inhibitor, exits on a broken stdout.
// Nothing here signals anything: the session's pid reaches the hold only as
// tail's --pid, which tail polls.
func inhibitStart(dir string, args []string) (started, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return started{}, err
	}
	out, err := os.CreateTemp(dir, "awake-*.log")
	if err != nil {
		return started{}, err
	}
	defer func() { _ = out.Close(); _ = os.Remove(out.Name()) }() //nolint:errcheck // the hold keeps its own descriptor to the file
	tree, err := gp.Start(gp.Detached{Path: args[0], Args: args[1:], Output: out})
	if tree.Leader == nil {
		return started{}, errors.Join(err, errors.New("no hold was started"))
	}
	done := make(chan *os.ProcessState, 1)
	go func() { st, _ := tree.Leader.Wait(); done <- st }() //nolint:errcheck // a nil state reads as exit -1
	select {
	case st := <-done:
		code := -1
		if st != nil {
			code = st.ExitCode()
		}
		b, _ := io.ReadAll(io.NewSectionReader(out, 0, 4<<10)) //nolint:errcheck // what was read is the word
		return started{ended: true, code: code, said: lastWord(string(b))}, nil
	case <-time.After(inhibitWindow):
		// No Release: the goroutine's Wait owns the leader and reaps the hold if it ends while
		// this process runs; done holds one, so that send never blocks. Release beside a Wait
		// races on the process's pid.
		return started{warn: err}, nil
	}
}

// pgrepPath is where pgrep is on macOS and systemd's distributions alike.
const pgrepPath = "/usr/bin/pgrep"

// lastWord is the last line a refusal printed, "" for none.
func lastWord(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
