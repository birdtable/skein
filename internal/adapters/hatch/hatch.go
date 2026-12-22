// Package hatch arms a clone's git hooks through hatch:
// `hatch hook arm` installs a ref's hooks folder into the clone's git dir and
// points core.hooksPath there, so no branch checked out in it changes what
// runs, and `hatch hook armed` proves it. It is the one place skein runs
// hatch (R8), and it decides nothing: which folder, from which ref, and
// whether to, are internal/app/lifecycle's.
package hatch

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

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// binary is the program this package runs where the clone pins none, and
// goBinary the one that runs the clone's pinned hatch, as its hooks do:
// go tool -modfile=PinFile hatch, in the clone.
const (
	binary   = "hatch"
	goBinary = "go"
)

// PinFile is the go.mod, relative to a clone's top, that pins the clone's
// hatch: where it is, that hatch arms and reads the clone, never the
// machine's, which may be older than the pin it reads.
const PinFile = "tools/hatch.mod"

// Var names the hatch to run in place of the one on PATH: under go test,
// skein's stand-in (internal/tooling/standin), never the machine's.
const Var = "SKEIN_HATCH"

// Timeout bounds one run: arm reads a folder of git's objects and writes it.
const Timeout = time.Minute

// stopGrace is how long hatch's tree has, between SIGTERM and the kill, to
// finish once told to stop, where go-proc holds a grace (held).
const stopGrace = 5 * time.Second

// maxOutput is how much of each stream is kept: hatch says one reason.
const maxOutput = 64 << 10

// hatch's exit codes for arm and armed (hatch v0.11.0, internal/hook/arm.go).
const (
	exitArmed    = 0
	exitNotArmed = 1 // armed only
	exitRefused  = 2
	exitNoGit    = 3
)

// ErrInTest is a test that would run the machine's hatch.
var ErrInTest = errors.New("a test never runs the machine's hatch: set " + Var + " to a fake")

// Armer is spec.HookArmer through hatch.
type Armer struct{}

var _ spec.HookArmer = Armer{}

// Armed is `hatch hook armed --hooks folder --from from` in dir: true on
// exit 0, false with hatch's reason on exit 1, an error on anything else.
func (Armer) Armed(ctx context.Context, dir, folder, from string) (bool, string, error) {
	code, msg, err := run(ctx, dir, "armed", folder, from)
	switch {
	case err != nil:
		return false, "", err
	case code == exitArmed:
		return true, "", nil
	case code == exitNotArmed:
		return false, msg, nil
	}
	return false, "", failed("armed", code, msg)
}

// Arm is `hatch hook arm --hooks folder --from from` in dir.
func (Armer) Arm(ctx context.Context, dir, folder, from string) error {
	code, msg, err := run(ctx, dir, "arm", folder, from)
	if err != nil {
		return err
	}
	if code != exitArmed {
		return failed("arm", code, msg)
	}
	return nil
}

// failed is a run that ended other than as asked, in hatch's own words.
func failed(verb string, code int, msg string) error {
	what := "hatch hook " + verb
	switch code {
	case exitRefused:
		what += " refused"
	case exitNoGit:
		what += ": git is not on PATH"
	default:
		what += fmt.Sprintf(" exited %d", code)
	}
	if msg != "" {
		return fmt.Errorf("%s: %s", what, msg)
	}
	return errors.New(what)
}

// Argv is the command line after the program: verb, its hooks folder and
// its ref. A folder or a ref that would read as a flag is refused.
func Argv(verb, folder, from string) ([]string, error) {
	if verb != "arm" && verb != "armed" {
		return nil, fmt.Errorf("%q is not arm or armed", verb)
	}
	if folder == "" || from == "" || strings.HasPrefix(folder, "-") || strings.HasPrefix(from, "-") {
		return nil, fmt.Errorf("%q and %q are not a hooks folder and a ref", folder, from)
	}
	return []string{"hook", verb, "--hooks", folder, "--from", from}, nil
}

// run runs hatch's verb in dir and is its exit code and its last line on
// stderr (or stdout), or an error when it could not run: ErrNoArmer where there is no
// hatch to run.
func run(ctx context.Context, dir, verb, folder, from string) (int, string, error) {
	args, err := Argv(verb, folder, from)
	if err != nil {
		return 0, "", err
	}
	e, err := environ.From(ctx)
	if err != nil {
		return 0, "", err
	}
	prog, pre, err := program(e, dir)
	if err != nil {
		return 0, "", err
	}
	runcost.Started(runcost.Name("hatch", args...))
	defer runcost.Trace("hatch hook " + verb)()
	r, err := proc.Run(ctx, held(proc.Cmd{Path: prog, Args: append(pre, args...), Dir: dir, Env: Env(e.List()), Timeout: Timeout, MaxOutput: maxOutput}))
	// armed says why on stdout, a refusal on stderr: the reason is either
	msg := lastLine(string(r.Stderr))
	if msg == "" {
		msg = lastLine(string(r.Stdout))
	}
	var ended proc.Ended
	switch {
	case ctx.Err() != nil:
		return 0, "", fmt.Errorf("hatch hook %s: %w", verb, ctx.Err())
	case errors.As(err, &ended) && ended.Why == proc.WhyDeadline:
		return 0, "", fmt.Errorf("hatch hook %s: no end in %s, so it was ended with what it started: %w", verb, Timeout, context.DeadlineExceeded)
	case err != nil:
		return 0, "", fmt.Errorf("hatch hook %s: %w", verb, err)
	}
	return r.Code, msg, nil
}

// held is c with stopGrace where go-proc holds a grace for it: on Unix the
// tree is sent SIGTERM and killed once the grace is gone. On Windows go-proc
// holds none for a run without a console, so c runs without one and its tree
// is ended at once, never sent a signal it cannot catch.
func held(c proc.Cmd) proc.Cmd {
	g := c
	g.Grace = stopGrace
	if _, err := proc.Holds(g); errors.Is(err, proc.ErrNotHeld) {
		return c
	}
	return g
}

// lastLine is the last line of s with text: hatch's reason, after any usage.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for _, l := range slices.Backward(lines) {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "hatch ") {
			return l
		}
	}
	return strings.TrimSpace(lines[0])
}

// program is the hatch to run in dir, in the environment e, and the arguments ahead of its own:
// Var when it is set, which must be an absolute path; else, where dir holds
// PinFile, go tool of the hatch it pins (Pinned); else hatch on PATH;
// spec.ErrNoArmer where the one it needs is not on PATH. Under go test only
// Var is run.
func program(e environ.Env, dir string) (string, []string, error) {
	if p := e.Get(Var); p != "" {
		if !filepath.IsAbs(p) {
			return "", nil, fmt.Errorf("%s=%q is not an absolute path", Var, p)
		}
		return p, nil, nil
	}
	if testing.Testing() {
		return "", nil, ErrInTest
	}
	var p string
	var err error
	pre := Pinned(dir)
	if pre != nil {
		p, err = e.LookPath(goBinary, func() (string, error) { return exec.LookPath(goBinary) }, exec.LookPath)
	} else {
		p, err = e.LookPath(binary, func() (string, error) { return exec.LookPath(binary) }, exec.LookPath)
	}
	if err != nil {
		return "", nil, spec.ErrNoArmer
	}
	return p, pre, nil
}

// Pinned is the arguments ahead of hatch's own where dir holds PinFile,
// which go runs as the hatch it pins, or nil where it pins none and hatch
// on PATH runs.
func Pinned(dir string) []string {
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(PinFile))); err != nil {
		return nil
	}
	return []string{"tool", "-modfile=" + PinFile, binary}
}

// Env is environ as go-gitrun's gitenv.Env makes it, which the ticket names:
// without every variable whose name starts GIT_, in any case, since arm
// refuses GIT_DIR and GIT_CONFIG* beside it, then with no system config and
// no prompt. The home stays, as hatch reads only the clone's own config.
func Env(environ []string) []string {
	out := make([]string, 0, len(environ)+2)
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(strings.ToUpper(name), "GIT_") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
}
