package gitread

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Every git skein runs on a worktree carries --no-optional-locks, and
// GIT_OPTIONAL_LOCKS=0 where skein sets git's environment (#179). git status refreshes the index under
// index.lock; the watch and the view read every agent's worktree every few
// seconds under a timeout, so a read killed there would leave an empty lock,
// and the next git add in that worktree refuses until a person removes it.
//
// What it costs when this fails: an agent's commit refused by a lock no
// process holds, from a read nobody asked to write.
func TestEveryGitReadTakesNoOptionalLock(t *testing.T) {
	bin := t.TempDir()
	log := filepath.Join(bin, "calls")
	script := `#!/bin/sh
echo "$GIT_OPTIONAL_LOCKS $*" >> "` + log + `"
echo "## main...origin/main"
`
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil { //nolint:gosec // a test's fake git, run by the test
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	dir := t.TempDir()
	ctx := context.Background()
	_, _ = Read(ctx, dir)
	_, _ = Show(ctx, dir, "origin/main", "phase.json")
	_, _ = Files(ctx, dir, "origin/main", "docs/runs")
	_, _ = Outgoing(ctx, dir)
	_, _ = Remote(ctx, dir)
	_, _ = Root(ctx, dir)
	_ = Fetch(ctx, dir)

	b, _ := os.ReadFile(log)
	calls := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(calls) < 7 {
		t.Fatalf("only %d git calls were made:\n%s", len(calls), b)
	}
	// gitrun's runs (the status, #3517) carry the flag in their own prefix,
	// which keeps the index unwritten; Command's carry the variable too.
	for _, c := range calls {
		viaGitrun := strings.HasPrefix(strings.TrimSpace(c), "--no-replace-objects")
		if (!viaGitrun && !strings.HasPrefix(c, "0 ")) || !strings.Contains(c, "--no-optional-locks") {
			t.Errorf("a git read may take the index lock: %q", c)
		}
	}
}

// #179: a worktree's repository is its main clone's .git, and the locks
// listed there are the clone's own, each worktree's and each ref's, and none
// under objects/.
//
// What it costs when this fails: doctor reads a worktree's .git file as the
// repository, finds no lock, and the index.lock blocking every checkout in
// it goes unnamed, as e2e's did for a day.
func TestTheLocksAreListedFromAWorktreesCommonFolder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	clone, wt := filepath.Join(root, "clone"), filepath.Join(root, "wt")
	gitIn(t, root, "init", "-q", "-b", "main", clone)
	gitIn(t, clone, "commit", "-q", "--allow-empty", "-m", "first")
	gitIn(t, clone, "worktree", "add", "-q", "-b", "wt", wt)
	common, err := CommonDir(context.Background(), wt)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join(common, "index.lock"),
		filepath.Join(common, "refs", "remotes", "origin", "HEAD.lock"),
		filepath.Join(common, "worktrees", "wt", "index.lock"),
	}
	for _, p := range append(slices.Clone(want), filepath.Join(common, "objects", "ab", "x.lock")) {
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	locks, err := Locks(common)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range locks {
		got = append(got, l.Path)
		if l.Mod.IsZero() {
			t.Errorf("%s: no time read", l.Path)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("locks %v, want %v", got, want)
	}
	if r, err := Root(context.Background(), wt); err != nil || r != filepath.Dir(common) {
		t.Errorf("root %q, %v", r, err)
	}
}
