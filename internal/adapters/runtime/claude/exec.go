package claude

// The one place skein runs the claude program: nothing else in skein calls
// it. It runs only the calls
// that read: `claude --version` and `claude agents --json`, with a time
// limit, a cap on what it reads back, and the config home it is asked for.
// Everything that starts, attaches to or stops a session is built here as
// argv for a launcher or a person, and never run by this file.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// subAgents is claude agents, the session list and Agent View.
const subAgents = "agents"

// A Call is one run of claude: the words after the program, and the config
// home it runs in, "" for the default one (CLAUDE_CONFIG_DIR unset).
type Call struct {
	Args      []string
	ConfigDir string
}

func (c Call) String() string { return binary + " " + strings.Join(c.Args, " ") }

// A Runner runs one Call and returns its stdout. Exec is the machine's; a
// test hands in its own, or points SKEIN_CLAUDE at a fake.
type Runner func(ctx context.Context, c Call) ([]byte, error)

// The limits every call runs under.
const (
	// CallTimeout is the longest one call may take, when the caller's
	// context does not end sooner. C-33 measures the real cost.
	CallTimeout = 10 * time.Second
	// MaxOutput is the most read back from one call: a list of a few hundred
	// sessions is tens of KiB.
	MaxOutput = 8 << 20
)

// The ways a call fails, each with its cause kept.
var (
	ErrNotAllowed = errors.New("skein runs claude only to read: --version and agents --json")
	ErrMissing    = fmt.Errorf("claude is %w", spec.ErrNotInstalled)
	ErrTimeout    = error(timeoutError{})
	ErrTooLarge   = errors.New("claude printed more than skein reads")
	ErrInTest     = errors.New("a test never runs the machine's claude: set SKEIN_CLAUDE to a fake")
)

// timeoutError is ErrTimeout, which says it is a timeout, so an edge's record does too.
type timeoutError struct{}

func (timeoutError) Error() string { return "claude did not answer in time" }

// Timeout is true, as a network error's is.
func (timeoutError) Timeout() bool { return true }

// readOnly is whether args is one of the calls that only read. The rest of
// claude's commands are built as argv elsewhere and run by nobody here.
func readOnly(args []string) bool {
	switch {
	case len(args) == 1 && args[0] == "--version":
		return true
	case len(args) < 2 || args[0] != subAgents || args[1] != "--json":
		return false
	}
	rest := args[2:]
	if len(rest) > 0 && rest[0] == "--all" {
		rest = rest[1:]
	}
	if len(rest) == 0 {
		return true
	}
	return len(rest) == 2 && rest[0] == "--cwd" && filepath.IsAbs(rest[1])
}

// EnvSettings are the variables the runtime reads, which a watch must run
// with to read the sessions this one started: the claude, and the config
// home it defaults to.
var EnvSettings = []string{"SKEIN_CLAUDE", ConfigDirVar}

// ConfigDirVar is the variable that names Claude's config home: spec's, so
// a start's environment and a call's name the one variable.
const ConfigDirVar = spec.ConfigDirVar

// Program is the program a setup's PATH must reach, the setup environment's
// half of spec.SetupEnv.
func (*Claude) Program() string { return binary }

// EnvSettings is the package's EnvSettings, the setup environment's other
// half of spec.SetupEnv.
func (*Claude) EnvSettings() []string { return slices.Clone(EnvSettings) }

// program is the claude to run: SKEIN_CLAUDE when it is set, which must be
// an absolute path, or claude on PATH. Under go test only SKEIN_CLAUDE is
// run, so no test can reach the machine's own.
func program(e environ.Env) (string, error) {
	if p := e.Get("SKEIN_CLAUDE"); p != "" {
		if !filepath.IsAbs(p) {
			return "", fmt.Errorf("SKEIN_CLAUDE=%q is not an absolute path", p)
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

// env is the environment of a call: e, the fleet's or skein's own, with CLAUDE_CONFIG_DIR
// set to dir, or taken out for the default home.
func env(e environ.Env, dir string) []string {
	var out []string
	for _, kv := range e.List() {
		if !strings.HasPrefix(kv, ConfigDirVar+"=") {
			out = append(out, kv)
		}
	}
	if dir != "" {
		out = append(out, ConfigDirVar+"="+dir)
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
	runcost.Started(runcost.Name("claude", c.Args...))
	defer runcost.Trace("claude " + strings.Join(c.Args, " "))()
	r, err := gp.Run(ctx, gp.Cmd{
		Path: path, Args: c.Args, Dir: e.Dir(), Env: env(e, c.ConfigDir),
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
		// stderr is not repeated: it can hold a path or a name, and the exit
		// status is what a person needs to look further.
		return nil, fmt.Errorf("%s: exit status %d", c, r.Code)
	}
	return r.Stdout, nil
}
