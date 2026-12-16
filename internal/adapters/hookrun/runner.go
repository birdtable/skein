package hookrun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/hookrunner"
)

// MaxTimeout bounds a run whose context sets no deadline: go-proc runs
// nothing without one.
const MaxTimeout = time.Minute

// Runner is hookrunner.Runner over go-proc: the guard's port, with
// the hook's first word as an absolute path, run in Dir with the event's
// payload on its stdin. Its deadline is the context's.
type Runner struct {
	// Dir is the agent's worktree, where the hook runs.
	Dir string
	// Env is NAME=value pairs beside go-proc's bare environment.
	Env []string
}

// Run runs h on e and reports how it ended, as the port says: a run that
// did not exit of its own is exit -1 with the cause, and one ended by its
// context carries that context's error.
func (r Runner) Run(ctx context.Context, h hookrunner.Hook, e spec.Event) hookrunner.Result {
	if len(h.Argv) == 0 || h.Argv[0] == "" {
		return hookrunner.Result{Exit: -1, Err: hookrunner.ErrNoProgram}
	}
	if err := ctx.Err(); err != nil {
		return hookrunner.Result{Exit: -1, Err: err}
	}
	limit := MaxTimeout
	if at, ok := ctx.Deadline(); ok {
		limit = min(time.Until(at), MaxTimeout)
	}
	start := time.Now()
	runcost.Started(runcost.Name(h.Argv[0])) // the program alone: its arguments are the roster's
	defer runcost.Trace("hook " + filepath.Base(h.Argv[0]))()
	res, err := proc.Run(ctx, proc.Cmd{
		Path:      h.Argv[0],
		Args:      h.Argv[1:],
		Dir:       r.Dir,
		Env:       append(proc.Bare(), r.Env...),
		Stdin:     bytes.NewReader(e.Raw),
		Timeout:   max(limit, time.Millisecond),
		MaxOutput: MaxOutput,
	})
	out := hookrunner.Result{Exit: res.Code, Stdout: res.Stdout, Stderr: res.Stderr, Elapsed: time.Since(start)}
	switch {
	case ctx.Err() != nil:
		out.Exit, out.Err = -1, fmt.Errorf("hook %s: %w", h.Name, ctx.Err())
	case err != nil:
		out.Exit, out.Err = -1, fmt.Errorf("hook %s: %w", h.Name, deadlined(err))
	case res.End != proc.EndExited:
		out.Exit, out.Err = -1, fmt.Errorf("hook %s: it ended by %s", h.Name, res.End)
	}
	return out
}

// deadlined is err as context.DeadlineExceeded where go-proc ended the run
// at its timeout, which is the context's deadline, so the guard reads it as
// a timeout.
func deadlined(err error) error {
	var ended proc.Ended
	if errors.As(err, &ended) && ended.Why == proc.WhyDeadline {
		return fmt.Errorf("%w: %w", context.DeadlineExceeded, err)
	}
	return err
}
