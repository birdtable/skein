package clitest

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A HookRun is one process a session started for a hook, and what it cost
// once it ended: how long it took, and its own CPU time with that of the
// children it waited for.
type HookRun struct {
	cmd      *exec.Cmd
	from     time.Time
	out, err bytes.Buffer
}

// StartHook starts program as a session starts a hook: in dir, with in on
// its standard input, confined as Run is. program is the one hooks.json
// names, never this package's own build of skein. It is not waited for, and
// it ends with the test at the latest.
func StartHook(t *testing.T, program, dir string, env map[string]string, in string, args ...string) *HookRun {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), program, args...) //nolint:gosec // the program the test put in its hooks.json
	h := &HookRun{cmd: cmd}
	cmd.Dir, cmd.Env, cmd.Stdin = dir, runEnvFor(t, filepath.Dir(program), env), strings.NewReader(in)
	cmd.Stdout, cmd.Stderr = &h.out, &h.err
	h.from = time.Now()
	if err := cmd.Start(); err != nil {
		t.Errorf("start the hook %s %s: %v", program, strings.Join(args, " "), err)
		return nil
	}
	return h
}

// Pid is the process's.
func (h *HookRun) Pid() int { return h.cmd.Process.Pid }

// End ends the process, as a session that closes ends its hooks. Wait says
// what it cost.
func (h *HookRun) End() { _ = h.cmd.Process.Kill() } //nolint:errcheck // one that ended already is what End is for

// Wait waits for the process to end and is its output, how long it ran and
// the CPU time it took. One that End ended has the code -1.
func (h *HookRun) Wait() (r Result, took, cpu time.Duration) {
	_ = h.cmd.Wait() //nolint:errcheck // its exit status is in ProcessState
	took = time.Since(h.from)
	s := h.cmd.ProcessState
	return Result{Stdout: h.out.String(), Stderr: h.err.String(), Code: s.ExitCode()}, took, s.UserTime() + s.SystemTime()
}
