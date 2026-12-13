package gitread

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A clean worktree's tree is HEAD's, as git names it. A changed file, a
// staged one and an untracked one each leave no tree and say why, naming a
// path; an ignored file is not a change. A folder that is not a repository is
// an error, never a tree.
//
// What it costs when this fails: a run on unsaved changes is recorded as a
// proof of HEAD's tree, and a push of that tree skips its check.
func TestATreeIsReadOnlyFromACleanWorktree(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	gitIn(t, dir, "init", "-q", "-b", "main")
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "a\n")
	write(".gitignore", "built/\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "a")
	want := gitIn(t, dir, "rev-parse", "HEAD^{tree}")
	ctx := context.Background()

	if err := os.Mkdir(filepath.Join(dir, "built"), 0o700); err != nil {
		t.Fatal(err)
	}
	write("built/out", "x\n")
	if tree, why, err := CleanTree(ctx, dir); err != nil || tree != want || why != "" {
		t.Errorf("a clean worktree: %q %q %v, want %s", tree, why, err, want)
	}
	for _, c := range []struct {
		name string
		make func()
		undo func()
	}{
		{"a changed file", func() { write("a.txt", "b\n") }, func() { write("a.txt", "a\n") }},
		{"an untracked file", func() { write("new.txt", "n\n") }, func() { _ = os.Remove(filepath.Join(dir, "new.txt")) }},
		{"a staged file", func() { write("s.txt", "s\n"); gitIn(t, dir, "add", "s.txt") }, func() {
			gitIn(t, dir, "rm", "-q", "--cached", "s.txt")
			_ = os.Remove(filepath.Join(dir, "s.txt"))
		}},
	} {
		c.make()
		tree, why, err := CleanTree(ctx, dir)
		if err != nil || tree != "" || !strings.Contains(why, "changed or untracked") || !strings.Contains(why, ".txt") {
			t.Errorf("%s: %q %q %v, want no tree and why", c.name, tree, why, err)
		}
		c.undo()
	}
	if tree, _, err := CleanTree(ctx, isolate.TempDir(t)); err == nil || tree != "" {
		t.Errorf("a folder that is not a repository: %q %v, want an error", tree, err)
	}
}
