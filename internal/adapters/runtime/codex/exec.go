// Package codex is the runtime adapter for the Codex CLI. This file is the
// one place skein runs the codex program, and it runs only the calls that
// read: `codex --version` and `codex login status`, with a time limit, a cap
// on what it reads back, and the config home it is asked for. Anything that
// starts, resumes or stops a session is built as argv for a launcher, never
// run here.
package codex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/runcost"
)

// binary is the program's name on PATH.
const binary = "codex"

// ProgramVar names the codex skein runs in place of the one on PATH. Under
// go test it must name a fake: the machine's own is never run.
const ProgramVar = "SKEIN_CODEX"

// HomeVar is the variable that names Codex's config home.
const HomeVar = "CODEX_HOME"

// A Call is one run of codex: the words after the program, and the config
// home it runs in, "" for the default one (CODEX_HOME unset).
type Call struct {
	Args []string
	Home string
}

func (c Call) String() string { return binary + " " + strings.Join(c.Args, " ") }

// The limits every call runs under.
const (
	// CallTimeout is the longest one call may take, when the caller's
	// context does not end sooner.
	CallTimeout = 10 * time.Second
	// MaxOutput is the most read back from one call: a version line and a
	// login line are a few bytes.
	MaxOutput = 1 << 20
)

// The ways a call fails, each with its cause kept.
var (
	ErrNotAllowed = errors.New("skein runs codex only to read: --version and login status")
	ErrMissing    = errors.New("codex is not installed, or not on PATH")
	ErrTimeout    = errors.New("codex did not answer in time")
	ErrTooLarge   = errors.New("codex printed more than skein reads")
	ErrInTest     = errors.New("a test never runs the machine's codex: set " + ProgramVar + " to a fake")
)

// readOnly is whether args is one of the calls that only read.
func readOnly(args []string) bool {
	switch {
	case len(args) == 1 && args[0] == "--version":
		return true
	case len(args) == 2 && args[0] == "login" && args[1] == "status":
		return true
	}
	return false
}

// program is the codex to run: SKEIN_CODEX when it is set, which must be an
// absolute path, or codex on PATH. Under go test only SKEIN_CODEX is run, so
// no test can reach the machine's own.
func program(e environ.Env) (string, error) {
	if p := e.Get(ProgramVar); p != "" {
		if !filepath.IsAbs(p) {
			return "", fmt.Errorf("%s=%q is not an absolute path", ProgramVar, p)
		}
		return p, nil
	}
	if testing.Testing() {
		return "", ErrInTest
	}
	p, err := e.LookPath(binary, func() (string, error) { return exec.LookPath(binary) }, exec.LookPath)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrMissing, err)
	}
	return p, nil
}

// env is the environment of a call: skein's own, with CODEX_HOME set to
// home, or taken out for the default home.
func env(e environ.Env, home string) []string {
	var out []string
	for _, kv := range e.List() {
		if !strings.HasPrefix(kv, HomeVar+"=") {
			out = append(out, kv)
		}
	}
	if home != "" {
		out = append(out, HomeVar+"="+home)
	}
	return out
}

// Exec runs c on this machine, read-only, under CallTimeout and MaxOutput.
func Exec(ctx context.Context, c Call) ([]byte, error) {
	return run(ctx, c, CallTimeout, MaxOutput)
}

func run(ctx context.Context, c Call, timeout time.Duration, limit int) ([]byte, error) {
	if !readOnly(c.Args) {
		return nil, fmt.Errorf("%s: %w", c, ErrNotAllowed)
	}
	e, err := environ.From(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c, err)
	}
	path, err := program(e)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c, err)
	}
	runcost.Started(runcost.Name("codex", c.Args...))
	defer runcost.Trace("codex " + strings.Join(c.Args[:min(len(c.Args), 2)], " "))()
	r, err := gp.Run(ctx, gp.Cmd{
		Path: path, Args: c.Args, Dir: e.Dir(), Env: env(e, c.Home),
		Timeout: timeout, MaxOutput: limit,
	})
	ended, _ := errors.AsType[gp.Ended](err)
	switch {
	case ended.Why == gp.WhyCap:
		return nil, fmt.Errorf("%s: %w (%d bytes)", c, ErrTooLarge, limit)
	case ended.Why == gp.WhyDeadline:
		return nil, fmt.Errorf("%s: %w (%s)", c, ErrTimeout, timeout)
	case ctx.Err() != nil:
		return nil, fmt.Errorf("%s: %w", c, ctx.Err())
	case errors.Is(err, os.ErrNotExist):
		return nil, fmt.Errorf("%s: %w: %w", c, ErrMissing, err)
	case err != nil:
		return nil, fmt.Errorf("%s: %w", c, err)
	case r.Code != 0:
		// stderr is not repeated: it can hold a path or an account, and the
		// exit status is what a person needs to look further.
		return nil, fmt.Errorf("%s: exit status %d", c, r.Code)
	}
	return r.Stdout, nil
}
