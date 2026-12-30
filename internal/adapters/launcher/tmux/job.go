package tmux

// The one process skein hosts in the foreground: a heavy job's command,
// for skein job. It is here because R8 lets only the
// launchers host a process. The command is the agent's own, run as argv in
// the agent's shell's folder and environment, with its stdio. The slot's
// lock stays with skein job and is never passed down: a command
// that outlives a killed skein job holds no slot the slot does not name.
//
// The command runs in a tree of its own, through go-proc's Foreground:
// its process group, and every process descended from it
// across groups and sessions. HoldJob returns only once that tree is
// ended (#140): a test run's processes outlive their make, so the
// command's exit alone does not say when the box is free. An interrupt or
// a terminate goes to the tree; processes the command left behind when it
// exited are sent a terminate, and are killed after jobLeft.
//
// On Windows a detached run (spec.LettingLeave) lets a program leave that
// tree by asking to, so a session host it starts can run on. What left is
// past the run once the program that started it has exited: neither the run's
// end nor a stop reaches it. Any program of the run may ask. A run in its
// caller's own session lets none leave.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// jobLeft is how long processes a command left behind are given to end
// after their terminate, before they are killed: the operator's bound for
// a held run's leftovers (the audit's recommendation, 60 s).
var jobLeft = time.Minute //nolint:gochecknoglobals // test seam: a test shortens it

// HoldJob runs argv with this process's stdio, folder and environment,
// its own lines to w (skein job's, beside the command's stderr),
// handing it no descriptor of its own beyond the stdio, forwarding an
// interrupt, a quit, a hangup or a terminate to its tree, and returns its exit status once
// the tree is ended, as a shell reports it (go-proc's ShellStatus): 128 +
// the signal for one a signal ended on Unix. Each record
// is given the tree's id as soon as the command runs: skein job writes it
// into the slot, so jobs.Stop ends the run by that tree and never by a
// pattern.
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
	fore := proc.Fore{
		Path:    path,
		Args:    argv[1:],
		Env:     os.Environ(), //nolint:forbidigo // a held command gets its caller's environment, whole
		Forward: nil,          // go-proc's set: an interrupt, a quit, a hangup and a terminate on Unix, the console's own on Windows
		Left:    jobLeft,
		// A heavy run yields to the Engine's answers and the agents' hooks: it and every process it starts run below this one.
		Priority:       proc.PriorityLow,
		AllowBreakaway: spec.LetsLeave(ctx),
		Started: func(id proc.TreeID) error {
			for _, r := range record {
				if err := r(string(id)); err != nil {
					_, _ = fmt.Fprintf(w, "skein: the slot does not record the run's tree %s, so a stop will refuse it: %v\n", id, err) //nolint:errcheck // a stderr that fails has no one to tell
				}
			}
			return nil
		},
	}
	res, err := foreAtLow(ctx, w, fore, proc.Foreground)
	if res.Left {
		_, _ = fmt.Fprintf(w, "skein: the command exited, and processes it started still ran: skein sent them a terminate, held the slot until they exited, and killed what was left after %s\n", jobLeft) //nolint:errcheck // a stderr that fails has no one to tell
	}
	switch {
	case res.End == proc.EndExited, res.End == proc.EndSignal, res.End == proc.EndAbnormal:
		return res.ShellStatus(), err
	case err != nil:
		return 126, err
	}
	return 1, errors.New("the command's end could not be read")
}

// foreAtLow runs fore through run, and where the system refuses to start it
// below this process, before anything ran, says so on w and runs it at
// this process's own priority: a held run that did not start is worse than
// one that starts as the caller does.
func foreAtLow(ctx context.Context, w io.Writer, fore proc.Fore, run func(context.Context, proc.Fore) (proc.ForeResult, error)) (proc.ForeResult, error) {
	res, err := run(ctx, fore)
	if errors.Is(err, proc.ErrNotHeld) && fore.Priority != proc.PriorityNormal {
		_, _ = fmt.Fprintf(w, "skein: this system does not start a command below skein's own priority (%v), so it runs at skein's own\n", err) //nolint:errcheck // a stderr that fails has no one to tell
		fore.Priority = proc.PriorityNormal
		return run(ctx, fore)
	}
	return res, err
}
