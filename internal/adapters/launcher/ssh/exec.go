// Package ssh is the one place skein runs ssh (R8, ruling 16): a machine on
// the person's own network is reached by ssh and nothing else of skein's
// networking. It builds ssh's argv for a host under a fixed, minimal option
// set and runs it through Exec. Under go test only the fake SKEIN_SSH names
// runs.
package ssh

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
)

// sshProgram is the one program Exec runs.
const sshProgram = "ssh"

// The limits an ssh command runs under.
const (
	// ConnectTimeout is the seconds ssh itself waits to connect.
	ConnectTimeout = 10
	// ExecTimeout is the longest one call may take, the connect and the
	// remote command both; one that does not answer is a host that is stuck.
	ExecTimeout = 30 * time.Second
	// ExecMaxOutput is the most read back.
	ExecMaxOutput = 1 << 20
)

// The ways Exec refuses, each kept as the cause.
var (
	ErrNotSSH    = errors.New("the ssh runner runs ssh only")
	ErrSSHInTest = errors.New("a test never runs the machine's ssh: set SKEIN_SSH to a fake")
	ErrNoSSH     = errors.New("ssh is not installed, or not on PATH")
)

// ExitError is a command that ran and exited non-zero, with its status:
// ssh's own 255 when it could not connect, else the remote command's.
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

// Argv is ssh's argv for running remote on host: batch mode, so ssh never
// asks a person anything, a connect timeout, and the host and the command
// after "--", so a host that begins with a dash is never read as an option.
func Argv(host string, remote ...string) []string {
	argv := []string{sshProgram, "-o", "BatchMode=yes", "-o", fmt.Sprintf("ConnectTimeout=%d", ConnectTimeout), "--", host}
	return append(argv, remote...)
}

// sshPath is the ssh to run: SKEIN_SSH when it is set, which must be an
// absolute path, or ssh on PATH. Under go test only SKEIN_SSH runs.
func sshPath(e environ.Env) (string, error) {
	if p := e.Get("SKEIN_SSH"); p != "" {
		if !filepath.IsAbs(p) {
			return "", fmt.Errorf("SKEIN_SSH=%q is not an absolute path", p)
		}
		return p, nil
	}
	if testing.Testing() {
		return "", ErrSSHInTest
	}
	p, err := e.LookPath(sshProgram, func() (string, error) { return exec.LookPath(sshProgram) }, exec.LookPath)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoSSH, err)
	}
	return p, nil
}

// Exec is the Runner that runs ssh: argv must be ssh's, as argv and never a
// shell string, under ExecTimeout and ExecMaxOutput, with stdin closed.
func Exec(ctx context.Context, argv []string) ([]byte, error) {
	if len(argv) == 0 || argv[0] != sshProgram {
		return nil, fmt.Errorf("%q: %w", argv, ErrNotSSH)
	}
	e, err := environ.From(ctx)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", argv, err)
	}
	path, err := sshPath(e)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, ExecTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, path, argv[1:]...) //nolint:gosec // argv, of the one program Exec runs
	c.Dir, c.Env = e.Dir(), e.List()
	var out, errOut bytes.Buffer
	c.Stdout, c.Stderr = &out, &errOut
	c.WaitDelay = time.Second
	runcost.Started("ssh") // the host it reaches is the roster's, not the count's
	defer runcost.Trace("ssh " + strings.Join(argv[1:min(len(argv), 3)], " "))()
	err = c.Run()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, fmt.Errorf("%q: did not answer in %s", argv, ExecTimeout)
	case out.Len() > ExecMaxOutput:
		return nil, fmt.Errorf("%q: printed more than %d bytes", argv, ExecMaxOutput)
	}
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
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
