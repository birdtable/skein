package isolate

import (
	"errors"
	"os/exec"
	"testing"
)

// RunScript runs the executable at path with args and env (nil is clean()), and returns its
// standard output and exit code. A script that cannot start fails the test. It is the one place
// a repo test drives a script of the repo's own, outside the binary.
func RunScript(t testing.TB, path string, env []string, args ...string) (string, int) {
	t.Helper()
	if env == nil {
		env = clean()
	}
	c := exec.Command(path, args...) //nolint:gosec,noctx // the repo's own script, named by the test; go test -timeout holds the deadline
	c.Env = env
	out, err := c.Output()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return string(out), 0
	case errors.As(err, &ee):
		return string(out), ee.ExitCode()
	}
	t.Fatalf("running %s: %v", path, err)
	return "", 0
}
