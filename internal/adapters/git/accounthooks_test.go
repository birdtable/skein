package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/workspace"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// accountHooks gives the test a home whose global config names two config
// hooks, as a person's commit and push checks do: one on pre-push, which no
// write of skein's fires, and one on post-checkout, which a worktree add
// fires. Each appends its name to mark.
func accountHooks(t *testing.T) (mark string) {
	t.Helper()
	home := t.TempDir()
	mark = filepath.Join(home, "mark")
	cfg := ""
	for _, ev := range []string{"pre-push", "post-checkout"} {
		prog := filepath.Join(home, ev+".sh")
		if err := os.WriteFile(prog, []byte("#!/bin/sh\necho "+ev+" >>"+filepath.ToSlash(mark)+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		cfg += "[hook \"check-" + ev + "\"]\n\tcommand = " + filepath.ToSlash(prog) + "\n\tevent = " + ev + "\n"
	}
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	isolate.Home(t, home)
	return mark
}

// The regression on v0.2.3: an account whose global config names a
// config hook, on any event, had every worktree add and fast-forward refused
// by gitrun ("the configuration names a hook"). These writes need nothing of
// the account's config, so they read none of it: the add and the merge run,
// and neither hook runs, not even the post-checkout one the add would fire.
// The control is plain git with the same home, which runs the post-checkout
// hook, so the fixture is live. A hook the clone's own config names is still
// refused (TestAWorktreeAddRefusesAProgramTheMainClonesConfigNames).
//
// What it costs when this fails: on a machine whose person keeps a commit
// or push check as a config hook, no agent starts, and the roster's clone is
// never brought up to date.
func TestAnAccountsConfigHooksNeitherRefuseNorRunInAWrite(t *testing.T) { //nolint:paralleltest // serial: accountHooks sets HOME with t.Setenv
	clone, at := cloned(t)
	fleet, _ := behind(t) // made by plain git before the home names its hooks
	mark := accountHooks(t)
	root := t.TempDir()
	gitIn(t, clone, "worktree", "add", "-q", "--no-track", "-b", "skein/control", filepath.Join(root, "control"), "origin/main")
	if b, err := os.ReadFile(mark); err != nil || !strings.Contains(string(b), "post-checkout") {
		// a git older than config hooks runs none, and gitrun refuses none
		// before 2.54, so the control proves nothing there; the writes below
		// are held all the same
		t.Logf("control: %s ran no hook the account's config names", gitIn(t, clone, "version"))
	}
	_ = os.Remove(mark)

	ctx := context.Background()
	dir := filepath.Join(root, "agent")
	if err := (Writer{}).WorktreeAdd(ctx, clone, dir, "skein/agent", workspace.Ref{Name: "origin/main", Commit: at}, true); err != nil {
		t.Fatalf("worktree add: %v", err)
	}
	if got := gitIn(t, dir, "rev-parse", "HEAD"); got != at {
		t.Errorf("the worktree is at %s, want %s", got, at)
	}

	if err := (Writer{}).FastForward(ctx, fleet, "main", filepath.Join(fleet, ".git", "index.lock")); err != nil {
		t.Fatalf("fast-forward: %v", err)
	}
	if got, want := gitIn(t, fleet, "rev-parse", "HEAD"), gitIn(t, fleet, "rev-parse", "origin/main"); got != want {
		t.Errorf("the clone is at %s, want origin's %s", got, want)
	}
	if b, err := os.ReadFile(mark); err == nil {
		t.Errorf("a hook of the account's config ran:\n%s", b)
	}
}
