package gitread

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// accountHook sets, as the account's global config, a config hook on
// event that appends to mark. A git before 2.54, which gitrun refuses no
// such config on, holds the test all the same.
func accountHook(t *testing.T, event, mark string) {
	t.Helper()
	prog := filepath.Join(t.TempDir(), "hook.sh")
	if err := os.WriteFile(prog, []byte("#!/bin/sh\necho "+event+" >>"+mark+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	gitConfig(t, "hook.check-"+event+".command", prog, "hook.check-"+event+".event", event)
}

// The regression on v0.2.3: an account whose global config names a
// config hook had skein agent rename's worktree move refused by gitrun ("the
// configuration names a hook"). A move needs nothing of the account's
// config, so it reads none, and runs no hook of it.
//
// What it costs when this fails: on a machine whose person keeps a commit
// or push check as a config hook, no agent can be renamed.
func TestAWorktreeMoveReadsNothingOfTheAccountsConfig(t *testing.T) { //nolint:paralleltest // serial: accountHook sets HOME with t.Setenv
	root := t.TempDir()
	clone := filepath.Join(root, "clone")
	from, to := filepath.Join(root, "builder-2"), filepath.Join(root, "fixer-1")
	if err := os.MkdirAll(clone, 0o700); err != nil {
		t.Fatal(err)
	}
	gitIn(t, clone, "init", "-q", "-b", "main")
	gitIn(t, clone, "commit", "-q", "--allow-empty", "-m", "a")
	gitIn(t, clone, "worktree", "add", "-q", "-b", "skein/builder-2", from)
	mark := filepath.Join(root, "mark")
	accountHook(t, "pre-push", mark)

	if err := WorktreeMove(context.Background(), from, to); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(to); err != nil {
		t.Errorf("the worktree is not at its new place: %v", err)
	}
	if b, err := os.ReadFile(mark); err == nil {
		t.Errorf("a hook of the account's config ran:\n%s", b)
	}
}
