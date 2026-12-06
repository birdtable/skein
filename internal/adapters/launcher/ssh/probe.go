package ssh

import (
	"context"
	"errors"
)

// ArgvStrict is Argv with ssh held to the host keys the person already
// knows: a key that is unknown or changed is refused, never accepted, whatever
// the person's own ssh config says.
func ArgvStrict(host string, remote ...string) []string {
	argv := []string{sshProgram, "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
		"-o", "ConnectTimeout=10", "--", host}
	return append(argv, remote...)
}

// Probe runs one remote command on host, quoted as one line, under ArgvStrict:
// doctor's read-only questions of a host. A command that ran and exited
// non-zero is its status and ssh's stderr, with no error; an error is a call
// that did not run or did not answer.
func Probe(ctx context.Context, host string, remote ...string) (out string, status int, stderr string, err error) {
	b, err := Exec(ctx, ArgvStrict(host, Line(remote)))
	if ee, ok := errors.AsType[*ExitError](err); ok {
		return string(b), ee.Status, ee.Stderr, nil
	}
	return string(b), 0, "", err
}

// Needs are the programs a host must have on its PATH for skein to start agents there: skein
// itself, and the tmux that holds each session (Launcher).
var Needs = []string{"skein", "tmux"} //nolint:gochecknoglobals // a constant list, handed to doctor by the wiring
