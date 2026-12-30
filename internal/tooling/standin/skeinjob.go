package standin

import (
	"errors"
	"os/exec"
	"strings"
)

// skeinJob stands in for skein where a tier takes a slot: `job --json`
// declares the check and heavy-test jobs, and `job <name> -- <command>` adds
// name to the file log and runs the command on the stand-in's own streams,
// as skein job does once its slot is free. Anything else ends 2. It is a
// program, not a shell script, so a Task recipe finds and runs it on Windows.
func skeinJob(s sys, log string, args []string) (int, bool) {
	if strings.Join(args, " ") == "job --json" {
		return say(s.out, 0, `{"check": {"slots": 2}, "heavy-test": {"slots": 1}, "push": {"slots": 2}}`)
	}
	if len(args) < 4 || args[0] != "job" || args[2] != "--" {
		return say(s.errOut, 2, "fake skein: %s", join(args))
	}
	if err := appendLine(log, args[1]); err != nil {
		return failed(s, err)
	}
	c := exec.Command(args[3], args[4:]...) //nolint:forbidigo,gosec,noctx // cli.process.1, G204: the stand-in runs only the command a test's own tier hands skein job, as skein job would
	c.Env, c.Stdin, c.Stdout, c.Stderr = s.environ, s.in, s.out, s.errOut
	err := c.Run()
	if x, ok := errors.AsType[*exec.ExitError](err); ok {
		return x.ExitCode(), true
	}
	if err != nil {
		return failed(s, err)
	}
	return 0, true
}
