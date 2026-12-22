package tmux

// tmux's runner: the one place the tmux launcher runs tmux (R8).
// Under go test only the fake SKEIN_TMUX names runs. Its run and ExitError
// are its own, in run.go (#782).

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/environ"
)

// tmuxProgram is the one program Exec runs.
const tmuxProgram = "tmux"

// The limits a tmux command runs under.
const (
	// ExecTimeout is the longest one tmux command may take. tmux answers
	// in milliseconds; one that does not is a server that is stuck.
	ExecTimeout = 10 * time.Second
	// ExecMaxOutput is the most read back: a list of a few hundred sessions.
	ExecMaxOutput = 1 << 20
)

// The ways Exec refuses, each kept as the cause.
var (
	ErrNotTmux    = errors.New("the launcher runner runs tmux only")
	ErrTmuxInTest = errors.New("a test never runs the machine's tmux: set SKEIN_TMUX to a fake")
	ErrNoTmux     = errors.New("tmux is not installed, or not on PATH")
)

// tmuxPath is the tmux to run: SKEIN_TMUX when it is set, which must be an
// absolute path, or tmux on PATH. Under go test only SKEIN_TMUX runs.
func tmuxPath(e environ.Env) (string, error) {
	if p := e.Get("SKEIN_TMUX"); p != "" {
		if !filepath.IsAbs(p) {
			return "", fmt.Errorf("SKEIN_TMUX=%q is not an absolute path", p)
		}
		return p, nil
	}
	if testing.Testing() {
		return "", ErrTmuxInTest
	}
	p, err := e.LookPath(tmuxProgram, func() (string, error) { return exec.LookPath(tmuxProgram) }, exec.LookPath)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoTmux, err)
	}
	return p, nil
}

// execTimeout is ExecTimeout, or SKEIN_TMUX_TIMEOUT where SKEIN_TMUX names
// the tmux too: the acceptance suite's fake is a shell script, which a
// loaded machine can hold past 10 s while it does nothing wrong, so the
// suite gives it a minute. A hang still fails, at the minute; the machine's
// own tmux, found on PATH, keeps the 10 s.
func execTimeout(e environ.Env) time.Duration {
	if e.Get("SKEIN_TMUX") == "" {
		return ExecTimeout
	}
	if d, err := time.ParseDuration(e.Get("SKEIN_TMUX_TIMEOUT")); err == nil && d > 0 {
		return d
	}
	return ExecTimeout
}

// Exec is the Runner that runs tmux: argv must be tmux's, as argv and
// never a shell string, under ExecTimeout and ExecMaxOutput, with stdin
// closed.
func Exec(ctx context.Context, argv []string) ([]byte, error) {
	if len(argv) == 0 || argv[0] != tmuxProgram {
		return nil, fmt.Errorf("%q: %w", argv, ErrNotTmux)
	}
	e, err := environ.From(ctx)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", argv, err)
	}
	path, err := tmuxPath(e)
	if err != nil {
		return nil, err
	}
	return run(ctx, path, argv, execTimeout(e), ExecMaxOutput)
}
