package orca

// Orca's runner: the one place the Orca launcher runs orca. Under go test
// only the fake SKEIN_ORCA names runs.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// program is the one program Exec runs.
const program = "orca"

// The limits an orca command runs under.
const (
	// Timeout is the longest one orca command may take: one took up to 4 s
	// on a machine at rest.
	Timeout = 60 * time.Second
	// MaxOutput is the most read back: a list of every terminal, each with
	// a preview of its screen.
	MaxOutput = 8 << 20
)

// The ways Exec refuses, each kept as the cause.
var (
	ErrNotOrca    = errors.New("the orca runner runs orca only")
	ErrOrcaInTest = errors.New("a test never runs the machine's orca: set SKEIN_ORCA to a fake")
	ErrNoOrca     = errors.New("orca is not installed, or not on PATH")
)

// ExitError is a command that ran and exited non-zero, with its status.
type ExitError struct {
	Argv   []string
	Status int
	Stderr string
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("orca %s exited %d: %s", strings.Join(e.Argv[1:min(len(e.Argv), 3)], " "), e.Status, e.Stderr)
}

// ExitCode is the status it exited with.
func (e *ExitError) ExitCode() int { return e.Status }

// path is the orca to run in e: SKEIN_ORCA when it is set, which must be an
// absolute path, or orca on e's PATH. Under go test only SKEIN_ORCA runs.
func path(e environ.Env) (string, error) {
	if p := e.Get("SKEIN_ORCA"); p != "" {
		if !filepath.IsAbs(p) {
			return "", fmt.Errorf("SKEIN_ORCA=%q is not an absolute path", p)
		}
		return p, nil
	}
	if testing.Testing() {
		return "", ErrOrcaInTest
	}
	return onPath(e)
}

// onPath is orca on e's PATH.
func onPath(e environ.Env) (string, error) {
	p, err := e.LookPath(program, func() (string, error) { return exec.LookPath(program) }, exec.LookPath)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoOrca, err)
	}
	return p, nil
}

// Exec is the Runner that runs orca in the environment ctx carries, under
// Timeout. What orca printed comes
// back with the error of one that exited non-zero: Orca says why on stdout.
//
// It stays on os/exec, not go-proc's Run, as Superset's does: Run ends every
// process descended from the program, and a call that made Orca start its
// terminal host would end every agent the host holds.
func Exec(ctx context.Context, argv []string) ([]byte, error) {
	if len(argv) == 0 || argv[0] != program {
		return nil, fmt.Errorf("%q: %w", argv, ErrNotOrca)
	}
	e, err := environ.From(ctx)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", argv, err)
	}
	p, err := path(e)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	c := exec.CommandContext(ctx, p, argv[1:]...) //nolint:gosec // argv, of the one program this runner runs
	var out, errOut bytes.Buffer
	c.Stdout, c.Stderr = &out, &errOut
	c.Env, c.Dir = e.List(), e.Dir()
	c.WaitDelay = time.Second
	runcost.Started(runcost.Name(program, argv[1:]...))
	defer runcost.Trace(program + " " + strings.Join(argv[1:min(len(argv), 3)], " "))()
	err = c.Run()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, fmt.Errorf("orca %s did not answer in %s", strings.Join(argv[1:min(len(argv), 3)], " "), Timeout)
	case out.Len() > MaxOutput:
		return nil, fmt.Errorf("orca %s printed more than %d bytes", strings.Join(argv[1:min(len(argv), 3)], " "), MaxOutput)
	}
	if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
		return out.Bytes(), &ExitError{Argv: argv, Status: ee.ExitCode(), Stderr: strings.TrimSpace(errOut.String()[:min(errOut.Len(), 512)])}
	}
	return out.Bytes(), err
}

// Register registers Orca with Exec in l, as cmd/skein's wire does.
func Register(l *spec.Launchers) error {
	return l.Add(program, func(o spec.LauncherOptions) spec.Launcher {
		return &Launcher{Run: o.Runner(), Records: o.Records}
	}, Exec)
}
