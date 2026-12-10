package clitest

import (
	"os/exec"
	"testing"

	"github.com/birdtable/go-console/uitest"
)

// Pty runs the binary in dir at a pseudo-terminal cols wide and rows high, as
// a person at a terminal runs it: confined as Run is, with TERM set and no CI,
// so it asks what it would ask a person. go-console's pty driver reads the
// screen as a terminal emulator draws it. The pty and the binary's tree end
// when the test ends.
func Pty(t *testing.T, dir string, env map[string]string, cols, rows int, args ...string) *uitest.Pty {
	t.Helper()
	at := map[string]string{"TERM": "xterm-256color", "CI": ""}
	for k, v := range env {
		at[k] = v
	}
	cmd := exec.CommandContext(t.Context(), Binary(t), args...) //nolint:gosec // the binary this package built
	cmd.Dir = dir
	cmd.Env = runEnv(t, at)
	p, err := uitest.StartPty(t.Context(), cmd, cols, rows, false)
	if err != nil {
		t.Fatalf("could not start the binary at a pty: %v", err)
	}
	t.Cleanup(p.Close)
	return p
}
