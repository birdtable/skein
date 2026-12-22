package superset

// Superset's run and ExitError, the originals from package launcher's
// exec.go (#783); tmux keeps its own copies (#782).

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
)

// ExitError is a command that ran and exited non-zero, with its status, as
// Superset reads it.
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
// descended from the program when the program exits, and a superset call may start the host it talks to,
// which must outlive the call. A kill that reached it would end every
// agent it hosts, and the tests, which run the fake, cannot see it. It
// moves once go-proc can end the leader alone.
func run(ctx context.Context, path string, argv []string, limit time.Duration, maxOut int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	c := exec.CommandContext(ctx, path, argv[1:]...) //nolint:gosec // argv, of the one program each runner runs
	c.Stdin = nil
	e, err := environ.From(ctx)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", argv, err)
	}
	c.Dir, c.Env = e.Dir(), e.List()
	var out, errOut bytes.Buffer
	c.Stdout, c.Stderr = &out, &errOut
	c.WaitDelay = time.Second
	runcost.Started(runcost.Name("superset", argv[1:]...))
	defer runcost.Trace("superset " + strings.Join(argv[1:min(len(argv), 3)], " "))()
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
