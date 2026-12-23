package superset

// Superset's runner: the one place the Superset launcher runs superset.
// Under go test only the fake SKEIN_SUPERSET names runs. What
// it shares with tmux's runner, run, ExitError and RunnerFor, is in exec.go.

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// supersetProgram is the one program SupersetExec runs.
const supersetProgram = "superset"

// The limits a superset command runs under.
const (
	// Timeout is the longest one superset command may take: it
	// asks the host service, which makes a workspace in about a second, and
	// took past 30 s on a loaded machine.
	Timeout = 60 * time.Second
	// MaxOutput is the most read back: a snapshot of every
	// workspace on the host.
	MaxOutput = 8 << 20
)

// The ways SupersetExec refuses, each kept as the cause.
var (
	ErrNotSuperset    = errors.New("the superset runner runs superset only")
	ErrSupersetInTest = errors.New("a test never runs the machine's superset: set SKEIN_SUPERSET to a fake")
	ErrNoSuperset     = errors.New("superset is not installed, or not on PATH")
)

// supersetPath is the superset to run: SKEIN_SUPERSET when it is set, which
// must be an absolute path, or superset on PATH. Under go test only
// SKEIN_SUPERSET runs.
func supersetPath(e environ.Env) (string, error) {
	if p := e.Get("SKEIN_SUPERSET"); p != "" {
		if !filepath.IsAbs(p) {
			return "", fmt.Errorf("SKEIN_SUPERSET=%q is not an absolute path", p)
		}
		return p, nil
	}
	if testing.Testing() {
		return "", ErrSupersetInTest
	}
	return onPath(e)
}

// onPath is superset on e's PATH.
func onPath(e environ.Env) (string, error) {
	p, err := e.LookPath(supersetProgram, func() (string, error) { return exec.LookPath(supersetProgram) }, exec.LookPath)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoSuperset, err)
	}
	return p, nil
}

// Exec is the Runner that runs superset, the way tmux.Exec runs tmux,
// under SupersetTimeout. An agent's call goes past skein's own superset on its
// PATH (outsideWrapper).
func Exec(ctx context.Context, argv []string) ([]byte, error) {
	if len(argv) == 0 || argv[0] != supersetProgram {
		return nil, fmt.Errorf("%q: %w", argv, ErrNotSuperset)
	}
	ctx, err := outsideWrapper(ctx)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", argv, err)
	}
	e, err := environ.From(ctx)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", argv, err)
	}
	path, err := supersetPath(e)
	if err != nil {
		return nil, err
	}
	return run(ctx, path, argv, Timeout, MaxOutput)
}

// Register registers Superset with Exec in l, as cmd/skein's wire does.
// Every launcher it makes shares one memory of the terminals (seen.go): a
// round's plan and status each make one, and so does the next round.
func Register(l *spec.Launchers) error {
	memo := &terminalMemory{}
	return l.Add(supersetProgram, func(o spec.LauncherOptions) spec.Launcher {
		return &Launcher{Run: o.Runner(), Project: o.SupersetProject, Records: o.Records, Folder: o.Folder, Layout: o.Layout, Alive: o.Alive, memo: memo}
	}, Exec)
}
