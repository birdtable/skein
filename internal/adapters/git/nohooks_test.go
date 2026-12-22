package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// writeHook writes a hook of event into clone's own hooks folder, which
// appends the event to mark. The mark is written with forward slashes: git
// runs a hook through a shell on every system, Windows included, and that
// shell reads a backslash as an escape.
func writeHook(t *testing.T, clone, event, mark string) {
	t.Helper()
	hook := filepath.Join(clone, ".git", "hooks", event)
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho "+event+" >>'"+filepath.ToSlash(mark)+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
}

// ranHook is whether mark names event, and takes mark away for the next ask.
func ranHook(t *testing.T, mark, event string) bool {
	t.Helper()
	b, err := os.ReadFile(mark)
	_ = os.Remove(mark)
	return err == nil && strings.Contains(string(b), event)
}

// A worktree add and a fast-forward run none of the repository's own hooks,
// on every system: skein passes no hooks setting of its own, and gitrun's
// holds. The controls are the same add and merge by plain git, which run the hooks,
// so the hooks are live where this test passes.
//
// What it costs when this fails: a post-checkout or post-merge hook an agent
// wrote into the clone runs as the operator at the next agent's start or the
// watch's next fast-forward, around every guard skein puts on an agent.
func TestARepositorysHooksRunInNoWrite(t *testing.T) {
	t.Parallel()
	clone, at := cloned(t)
	root := isolate.TempDir(t)
	mark := filepath.Join(root, "mark")
	base := workspace.Ref{Name: "origin/main", Commit: at}
	ctx := context.Background()

	writeHook(t, clone, "post-checkout", mark)
	gitIn(t, clone, "worktree", "add", "-q", "--no-track", "-b", "skein/control", filepath.Join(root, "control"), base.Name)
	if !ranHook(t, mark, "post-checkout") {
		t.Fatal("control: plain git ran no post-checkout hook, so the test proves nothing")
	}
	if err := (Writer{}).WorktreeAdd(ctx, clone, filepath.Join(root, "agent"), "skein/agent", base, true); err != nil {
		t.Fatalf("worktree add: %v", err)
	}
	if ranHook(t, mark, "post-checkout") {
		t.Error("the worktree add ran the clone's post-checkout hook")
	}

	control, _ := behind(t)
	writeHook(t, control, "post-merge", mark)
	gitIn(t, control, "merge", "-q", "--ff-only", "refs/remotes/origin/main")
	if !ranHook(t, mark, "post-merge") {
		t.Fatal("control: plain git ran no post-merge hook, so the test proves nothing")
	}
	fleet, head := behind(t)
	writeHook(t, fleet, "post-merge", mark)
	if err := (Writer{}).FastForward(ctx, fleet, "main", filepath.Join(fleet, ".git", "index.lock")); err != nil {
		t.Fatalf("fast-forward: %v", err)
	}
	if gitIn(t, fleet, "rev-parse", "HEAD") == head {
		t.Fatal("the fast-forward moved nothing, so it fired no hook to hold off")
	}
	if ranHook(t, mark, "post-merge") {
		t.Error("the fast-forward ran the clone's post-merge hook")
	}
}

// No command line this package states carries a git setting (-c) of its
// own: the settings of a run are gitrun's, stated once.
//
// What it costs when this fails: a setting is stated in two places, and a
// Runner that runs the line as it stands runs git with one gitrun never
// checked.
func TestNoCommandLineStatesAGitSetting(t *testing.T) {
	t.Parallel()
	lines := map[string]func() ([]string, error){
		"add":          func() ([]string, error) { return AddArgv("/m", "/d", "b", workspace.Ref{Name: "origin/main"}, true) },
		"clone":        func() ([]string, error) { return CloneArgv("https://github.com/me/acme", "/d") },
		"remove":       func() ([]string, error) { return RemoveArgv("/m", "/d") },
		"fast-forward": func() ([]string, error) { return FastForwardArgv("/m", "main") },
		"unflip":       func() ([]string, error) { return UnflipBareArgv("/m") },
	}
	for name, line := range lines {
		argv, err := line()
		if err != nil || len(argv) < 2 || argv[0] != program {
			t.Errorf("%s: %q, %v", name, argv, err)
		}
		if slices.Contains(argv, "-c") {
			t.Errorf("%s states a git setting: %q", name, argv)
		}
	}
	if !slices.Contains(append(start(), "-c", "core.bare=false"), "-c") {
		t.Error("the check finds no setting in a line that states one")
	}
}
