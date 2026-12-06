package tmux

// The one process skein hosts in the foreground: a heavy job's command,
// for skein job. It is here because R8 lets only the
// launchers host a process. The command is the agent's own, run as argv in
// the agent's shell's folder and environment, with its stdio. The slot's
// lock stays with skein job and is never passed down (#3521): a command
// that outlives a killed skein job holds no slot the slot does not name.
//
// The command runs in a tree of its own, through go-proc's Foreground
// (#3545): its process group, and every process descended from it
// across groups and sessions. HoldJob returns only once that tree is
// ended (#140): a test run's processes outlive their make, so the
// command's exit alone does not say when the box is free. An interrupt or
// a terminate goes to the tree; processes the command left behind when it
// exited are sent a terminate, and are killed after jobLeft.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/birdtable/go-proc/proc"
)

// jobLeft is how long processes a command left behind are given to end
// after their terminate, before they are killed: the operator's bound for
// a held run's leftovers (#3545; the audit's recommendation, 60 s).
var jobLeft = time.Minute //nolint:gochecknoglobals // test seam: a test shortens it

// HoldJob runs argv with this process's stdio, folder and environment,
// its own lines to w (skein job's, beside the command's stderr; #3609),
// handing it no descriptor of its own beyond the stdio, forwarding an
// interrupt or a terminate to its tree, and returns its exit status once
// the tree is ended: 128 + the signal for one a signal ended. Each record
// is given the tree's id as soon as the command runs: skein job writes it
// into the slot, so jobs.Stop ends the run by that tree and never by a
// pattern (#3545).
func HoldJob(ctx context.Context, w io.Writer, argv []string, record ...func(tree string) error) (int, error) {
	if len(argv) == 0 {
		return 0, errors.New("no command to run")
	}
	if w == nil {
		w = io.Discard
	}
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return 127, err
	}
	res, err := proc.Foreground(ctx, proc.Fore{
		Path:    path,
		Args:    argv[1:],
		Env:     os.Environ(),                               //nolint:forbidigo // a held command gets its caller's environment, whole
		Forward: []os.Signal{os.Interrupt, syscall.SIGTERM}, //nolint:forbidigo // skein job forwards a terminate to the command it holds
		Left:    jobLeft,
		Started: func(id proc.TreeID) error {
			for _, r := range record {
				if err := r(string(id)); err != nil {
					_, _ = fmt.Fprintf(w, "skein: the slot does not record the run's tree %s, so a stop will refuse it: %v\n", id, err) //nolint:errcheck // a stderr that fails has no one to tell
				}
			}
			return nil
		},
	})
	if res.Left {
		_, _ = fmt.Fprintf(w, "skein: %s exited, and processes it started still ran: skein sent them a terminate, held the slot until they exited, and killed what was left after %s\n", argv[0], jobLeft) //nolint:errcheck // a stderr that fails has no one to tell
	}
	switch {
	case res.End == proc.EndSignal:
		if sig, ok := res.Signal.(syscall.Signal); ok {
			return 128 + int(sig), err
		}
		return 1, err
	case res.End == proc.EndExited:
		return res.Code, err
	case err != nil:
		return 126, err
	}
	return 1, errors.New("the command's end could not be read")
}
