package claudebg

// The claude launcher's own run and ExitError: an adapter stands alone, so
// it takes these rather than import tmux's. They hold os/exec, so they are
// not kernel/spec's.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/runcost"
)

// ExitError is a command that ran and exited non-zero, with its status and
// what it printed on each stream, cut short.
type ExitError struct {
	Argv   []string
	Status int
	Stdout string
	Stderr string
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("%q exited %d: %s", e.Argv, e.Status, strings.TrimSpace(e.Stderr))
}

// ExitCode is the status it exited with.
func (e *ExitError) ExitCode() int { return e.Status }

// said is the most of a stream an ExitError keeps.
const said = 512

// run runs path with argv's arguments, in a's folder and environment,
// under limit and max.
//
// It stays on os/exec, not go-proc's Run: Run ends every process descended
// from the program when the program exits, and claude --bg leaves the
// supervisor that hosts the session, which must outlive the call. A kill
// that reached it would end every agent it hosts, and the tests, which run
// the fake, cannot see it. The tmux launcher now starts its server broken out
// of the worker's job through go-proc; this launcher keeps os/exec until it
// has its own port onto that, which is its own change.
func run(ctx context.Context, path string, a around, argv []string, limit time.Duration, maxOut int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	c := exec.CommandContext(ctx, path, argv[1:]...) //nolint:gosec // argv, of the one program Exec runs
	c.Stdin = nil
	c.Dir, c.Env = a.dir, a.environ()
	var out, errOut bytes.Buffer
	c.Stdout, c.Stderr = &out, &errOut
	c.WaitDelay = time.Second
	runcost.Started(runcost.Name(Name, argv[1:]...))
	defer runcost.Trace(Name + " " + strings.Join(argv[1:min(len(argv), 3)], " "))()
	err := c.Run()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, fmt.Errorf("%q: did not answer in %s", argv, limit)
	case out.Len() > maxOut:
		return nil, fmt.Errorf("%q: printed more than %d bytes", argv, maxOut)
	case errors.Is(err, exec.ErrWaitDelay):
		// claude exited 0 and something it left running, the supervisor,
		// still holds its streams: what it printed is whole.
		return out.Bytes(), nil
	}
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		return out.Bytes(), &ExitError{Argv: argv, Status: ee.ExitCode(), Stdout: head(out.String()), Stderr: head(errOut.String())}
	}
	if err != nil {
		return nil, fmt.Errorf("%q: %w", argv, err)
	}
	return out.Bytes(), nil
}

// head is s cut to what an ExitError keeps.
func head(s string) string {
	if len(s) > said {
		return s[:said]
	}
	return s
}
