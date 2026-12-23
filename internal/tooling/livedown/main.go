// Command livedown keeps a live check's processes by pid when it starts and ends those pids when
// it is over; scripts/live-down builds and runs it. Never by a pattern: a kill by name from one
// check reached other agents' jobs on the whole machine, so it takes numbers only.
//
//	livedown save FILE PID...   note each process, with when it started
//	livedown stop FILE          end each saved process and what it started, only the ones still
//	                            the process that was saved, then remove the file
//
// The start is kept beside the pid, so a pid the machine has since given to another process is left
// alone. On Windows a pid is Windows' own: Git Bash's $! is not one, and its ps prints it as WINPID.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	goproc "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/adapters/proc"
)

// grace is how long a process has to end by itself, where the system can ask it to, before it is
// killed.
const grace = 10 * time.Second

var (
	errUsage = errors.New("usage: scripts/live-down save FILE PID... | stop FILE")
	errName  = errors.New("is not a pid; it takes numbers, never a name or a pattern")
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) //nolint:forbidigo // the helper's one exit, and its two streams
}

// run is the command's exit: 0, 2 for a line it does not take, 1 for one it could not do.
func run(args []string, out, errs io.Writer) int {
	err := errUsage
	switch {
	case len(args) >= 3 && args[0] == "save":
		err = save(args[1], args[2:])
	case len(args) == 2 && args[0] == "stop":
		err = stop(args[1], out)
	}
	if err == nil {
		return 0
	}
	if _, werr := fmt.Fprintln(errs, err); werr != nil {
		return 1
	}
	if errors.Is(err, errUsage) || errors.Is(err, errName) {
		return 2
	}
	return 1
}

// save adds each pid and its start to file, all of them or, where one is refused, none.
func save(file string, pids []string) error {
	var b strings.Builder
	for _, p := range pids {
		pid, err := strconv.ParseUint(p, 10, 31)
		if err != nil {
			return fmt.Errorf("live-down: '%s' %w", p, errName)
		}
		born, err := goproc.StartOf(int(pid))
		if errors.Is(err, goproc.ErrNoProcess) {
			return fmt.Errorf("live-down: no process %d to save", pid)
		}
		if err != nil {
			return fmt.Errorf("live-down: process %d: %w", pid, err)
		}
		when := proc.FormatStart(born)
		if when == "" {
			return fmt.Errorf("live-down: process %d: the system does not say when it started", pid)
		}
		fmt.Fprintf(&b, "%d\t%s\n", pid, when)
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // the file the person names
	if err != nil {
		return fmt.Errorf("live-down: %w", err)
	}
	_, werr := f.WriteString(b.String())
	if err := errors.Join(werr, f.Close()); err != nil {
		return fmt.Errorf("live-down: %w", err)
	}
	return nil
}

// stop ends each process file holds that is still the one saved, and removes file once none of them
// is left. A file it cannot read whole ends nothing.
func stop(file string, out io.Writer) error {
	b, err := os.ReadFile(file) //nolint:gosec // the file the person names
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("live-down: %s does not exist; nothing was saved", file)
	}
	if err != nil {
		return fmt.Errorf("live-down: %w", err)
	}
	type saved struct {
		pid  int
		when string
	}
	var all []saved
	for line := range strings.Lines(string(b)) {
		p, when, _ := strings.Cut(strings.TrimSpace(line), "\t")
		pid, err := strconv.ParseUint(p, 10, 31)
		if err != nil || when == "" {
			return fmt.Errorf("live-down: %s holds a line that is not a pid and its start, and nothing was ended: %q", file, line)
		}
		all = append(all, saved{int(pid), when})
	}
	var left error
	for _, s := range all {
		said, err := end(s.pid, s.when)
		if err != nil {
			left = errors.Join(left, fmt.Errorf("live-down: %d: %w", s.pid, err))
			continue
		}
		if _, err := fmt.Fprintf(out, "live-down: %d %s\n", s.pid, said); err != nil {
			return err
		}
	}
	if left != nil {
		return left
	}
	return os.Remove(file) //nolint:gosec // the file the person names
}

// end ends process pid and what it started, where it is still the one that started at when, and
// says what became of it.
func end(pid int, when string) (string, error) {
	born, err := goproc.StartOf(pid)
	switch {
	case errors.Is(err, goproc.ErrNoProcess):
		return "had already ended", nil
	case err != nil:
		return "", err
	case !proc.StartMatches(when, born):
		return "is another process now; left alone", nil
	}
	if _, err := goproc.EndTree(pid, grace); err != nil && !errors.Is(err, goproc.ErrStale) {
		return "", err
	}
	return "was stopped", nil
}
