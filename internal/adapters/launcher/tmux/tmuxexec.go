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
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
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
	argv, unset := sessionEnv(systemArgv(argv, filepath.Separator), func() bool { return hasEnv(e) })
	if len(argv) > 1 && argv[1] == "new-session" {
		// new-session is the call that brings the psmux server into being, and
		// the server owns every pane. It starts detached and broken out of the
		// worker's job so the server, and the sessions it hosts, outlive the
		// worker and skein down on Windows (server.go, #615). The short query and
		// kill calls stay on run: waited on, their output read.
		return startServer(ctx, path, argv, unset, execTimeout(e), ExecMaxOutput)
	}
	return run(ctx, path, argv, unset, execTimeout(e), ExecMaxOutput)
}

// systemArgv is argv for a system whose paths are split by sep: on Windows,
// whose folders have no mode bits and which may have no sh, a command loses
// the words that narrow its umask (spec.Narrowed).
func systemArgv(argv []string, sep rune) []string {
	if sep == '\\' {
		return spec.Unnarrowed(argv)
	}
	return argv
}

// hasEnv is whether e's PATH holds the env program a session's command
// starts through (homeArgv). A Windows PC has none.
func hasEnv(e environ.Env) bool {
	_, err := e.LookPath("env", func() (string, error) { return exec.LookPath("env") }, exec.LookPath)
	return err == nil
}

// sessionEnv is argv as tmux is to run it, and the variables its own
// environment is to lack. With an env program it is argv as it is. Without
// one, a new-session's command loses its "env -u NAME" words, however many,
// which nothing could run, and each NAME is taken from tmux's environment
// instead: psmux, the tmux of a machine with no env, gives a session the
// environment of the command that made it, not its server's. hasEnv is asked
// only of a new-session that starts through env, never of the calls a round
// repeats, and never of one with no command left to run after the unsets.
func sessionEnv(argv []string, hasEnv func() bool) (out, unset []string) {
	i := slices.Index(argv, "--")
	if len(argv) < 2 || argv[1] != "new-session" || i < 0 || i+1 >= len(argv) || argv[i+1] != "env" {
		return argv, nil
	}
	j := i + 2
	for j+1 < len(argv) && argv[j] == "-u" {
		unset = append(unset, argv[j+1])
		j += 2
	}
	if len(unset) == 0 || j >= len(argv) || hasEnv() {
		return argv, nil
	}
	return slices.Concat(argv[:i+1], argv[j:]), unset
}
