package isolate

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// toolsDir is the run's folder for the tools Tool installs, outside the clone:
// one per test process, found again from its pid, so no state is held.
func toolsDir() string {
	return filepath.Join(os.TempDir(), "skein-tools-"+strconv.Itoa(os.Getpid()))
}

// Tool is the binary go install builds for module, a pinned tool a test
// runs (hatch names for R7, #3535), installed once per run into a folder
// of the run's own outside the clone, which CleanTools removes. Two tests
// that ask at once may both install it: go install writes the binary under
// another name and renames it, so each finds a whole one. A module that
// cannot be built fails the test, naming it.
func Tool(t testing.TB, name, module string) string {
	t.Helper()
	dir := toolsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, name)
	if _, err := os.Stat(bin); err == nil {
		return bin
	}
	if out, code := Exec(t, "", append(clean(), "GOBIN="+dir), "", "go", "install", module); code != 0 {
		t.Fatalf("go install %s: exit %d\n%s", module, code, out)
	}
	return bin
}

// CleanTools removes the folder Tool installed into. A suite's TestMain
// calls it after the run.
func CleanTools() {
	_ = os.RemoveAll(toolsDir()) //nolint:errcheck // a temporary folder; nothing to tell
}

// Exec runs bin with args in dir ("" for this one), with env, clean()
// when nil, and stdin when it is not "": its stdout and stderr together and
// its exit code. A run that did not start fails the test.
func Exec(t testing.TB, dir string, env []string, stdin, bin string, args ...string) (string, int) {
	t.Helper()
	if env == nil {
		env = clean()
	}
	c := exec.Command(bin, args...) //nolint:forbidigo,gosec,noctx // the test helper's one child: a tool or git, named by the test, waited on whole; go test -timeout holds the deadline
	c.Dir, c.Env = dir, env
	if stdin != "" {
		c.Stdin = strings.NewReader(stdin)
	}
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	err := c.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return out.String(), 0
	case errors.As(err, &ee):
		return out.String(), ee.ExitCode()
	}
	t.Fatalf("running %s: %v\n%s", bin, err, out.String())
	return "", 0
}
