package gitread

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-testkit"
)

// A worktree's own config can name a program: core.fsmonitor is run by git
// status, and a hook by several commands. skein reads agents' worktrees as
// the watch's and the view's user, outside the agent's deny rules and its
// guards, so none of its reads may run one (#231). The control is plain git
// on the same worktree, which does run it.
//
// What it costs when this fails: an agent that sets core.fsmonitor in its
// worktree has the watch run its program, around every guard it has.
func TestAReadOfAWorktreeRunsNothingItsConfigNames(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	wt, marker := filepath.Join(root, "wt"), filepath.Join(root, "marker")
	script := filepath.Join(root, "monitor.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho ran >>"+marker+"\nexit 0\n"), 0o700); err != nil { //nolint:gosec // a script the test runs
		t.Fatal(err)
	}
	gitIn(t, root, "init", "-q", "-b", "main", wt)
	_ = os.WriteFile(filepath.Join(wt, "a.txt"), []byte("a\n"), 0o600)
	gitIn(t, wt, "add", ".")
	gitIn(t, wt, "commit", "-q", "-m", "a")
	gitIn(t, wt, "config", "core.fsmonitor", script)
	hooks := filepath.Join(wt, ".git", "hooks")
	_ = os.MkdirAll(hooks, 0o700)
	_ = os.WriteFile(filepath.Join(hooks, "reference-transaction"), []byte("#!/bin/sh\necho hook >>"+marker+"\n"), 0o700) //nolint:gosec // a script the test runs

	// control: git as anyone runs it reads the config and runs the program
	ctl := exec.Command("git", "-C", wt, "status", "--porcelain")
	ctl.Env = testkit.Clean(os.Environ())
	if out, err := ctl.CombinedOutput(); err != nil {
		t.Fatalf("control: %v\n%s", err, out)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Skip("this git does not run core.fsmonitor from a plain status, so the control proves nothing")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()
	_, _ = Read(ctx, wt)
	_, _ = Outgoing(ctx, wt)
	_, _ = Remote(ctx, wt)
	_, _ = Root(ctx, wt)
	_, _ = Show(ctx, wt, "HEAD", "a.txt")
	_, _ = Files(ctx, wt, "HEAD", ".")
	if b, err := os.ReadFile(marker); err == nil {
		t.Errorf("a read of the worktree ran what its config names:\n%s", b)
	}
}
