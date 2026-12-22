package tmux

// tmux's own run and ExitError: package launcher keeps its copies for
// Superset, and an adapter stands alone, so tmux takes these
// rather than import another adapter's. They hold os/exec, so they are not
// kernel/spec's (#782).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Register registers tmux and the heavy-job host in l, as cmd/skein's wire
// does (#782): the one launcher that runs its program through Exec.
func Register(l *spec.Launchers) error {
	return errors.Join(
		l.Add(tmuxProgram, func(o spec.LauncherOptions) spec.Launcher { return &Launcher{Run: o.Runner()} }, Exec),
		l.SetJobHost(HoldJob),
	)
}

// ExitError is a command that ran and exited non-zero, with its status, as
// tmux.go's exitCode reads it.
type ExitError struct {
	Argv   []string
	Status int
	Stderr string
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("%q exited %d: %s", e.Argv, e.Status, e.Stderr)
}

// ExitCode is the status it exited with.
func (e *ExitError) ExitCode() int { return e.Status }

// run runs path with argv's arguments under limit and max.
//
// It stays on os/exec, not go-proc's Run: Run ends every process
// descended from the program when the program exits, and tmux new-session forks the tmux server,
// which must outlive the call. A kill that reached it would end every
// agent it hosts, and the tests, which run the fake, cannot see it. It
// moves once go-proc can end the leader alone.
func run(ctx context.Context, path string, argv []string, limit time.Duration, maxOut int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	c := exec.CommandContext(ctx, path, argv[1:]...) //nolint:gosec // argv, of the one program Exec runs
	c.Stdin = nil
	e, err := environ.From(ctx)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", argv, err)
	}
	c.Dir, c.Env = e.Dir(), e.List()
	var out, errOut bytes.Buffer
	c.Stdout, c.Stderr = &out, &errOut
	c.WaitDelay = time.Second
	runcost.Started(runcost.Name("tmux", argv[1:]...))
	defer runcost.Trace("tmux " + strings.Join(argv[1:min(len(argv), 3)], " "))()
	err = c.Run()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, fmt.Errorf("%q: did not answer in %s", argv, limit)
	case out.Len() > maxOut:
		return nil, fmt.Errorf("%q: printed more than %d bytes", argv, maxOut)
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		msg := errOut.String()
		if len(msg) > 512 {
			msg = msg[:512]
		}
		return out.Bytes(), &ExitError{Argv: argv, Status: ee.ExitCode(), Stderr: msg}
	}
	if err != nil {
		return nil, fmt.Errorf("%q: %w", argv, err)
	}
	return out.Bytes(), nil
}
