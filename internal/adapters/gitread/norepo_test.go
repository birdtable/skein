package gitread

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A repository git did not read is a failed reading, live and kept: never
// "in no repository", and never kept, so it is read again once it is mended.
//
// What it costs when this fails: a clone git cannot read is kept on disk as
// no clone, and every command after says nothing of it (R5).
func TestARepositoryGitDidNotReadIsNotKeptAsNone(t *testing.T) { //nolint:paralleltest // serial: it empties the process's kept git reads
	keptOnDisk(t)
	root := isolate.TempDir(t)
	format, bare := filepath.Join(root, "format"), filepath.Join(root, "bare")
	gitIn(t, root, "init", "-q", format)
	gitIn(t, root, "init", "-q", "--bare", bare)
	config := filepath.Join(format, ".git", "config")
	good, err := os.ReadFile(config)
	must(t, err)
	gitIn(t, format, "config", "core.repositoryformatversion", "99")
	agedBack(t, root)

	for _, dir := range []string{format, bare} {
		if top, err := Toplevel(t.Context(), dir); err == nil || errors.Is(err, ErrNotARepo) || top != "" {
			t.Errorf("Toplevel of %s: %q, %v, want a failed reading", filepath.Base(dir), top, err)
		}
		if top, err := KeptToplevel(t.Context(), dir); err == nil || errors.Is(err, ErrNotARepo) || top != "" {
			t.Errorf("KeptToplevel of %s: %q, %v, want a failed reading", filepath.Base(dir), top, err)
		}
	}
	must(t, os.WriteFile(config, good, 0o600))
	newProcess()
	if top, err := KeptToplevel(t.Context(), format); err != nil || !sameDir(top, format) {
		t.Errorf("mended, it reads %q, %v, want %s", top, err, format)
	}
}

// A worktree of a bare repository, and one of a clone whose git folder is
// kept elsewhere, moves as any other does: neither has a main checkout for
// git to run in, and gitrun reads such a git folder only where it is named.
//
// What it costs when this fails: skein agent rename refuses every agent whose
// main clone is a bare one.
func TestAWorktreeWithNoMainCheckoutMoves(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"bare", "separate"} {
		root := isolate.TempDir(t)
		seed, store := filepath.Join(root, "seed"), filepath.Join(root, "store.git")
		from, to := filepath.Join(root, "builder-2"), filepath.Join(root, "fixer-1")
		at := store
		if kind == "bare" {
			gitIn(t, root, "init", "-q", "-b", "main", seed)
			gitIn(t, seed, "commit", "-q", "--allow-empty", "-m", "a")
			gitIn(t, root, "clone", "-q", "--bare", seed, store)
		} else {
			gitIn(t, root, "init", "-q", "-b", "main", "--separate-git-dir", store, seed)
			gitIn(t, seed, "commit", "-q", "--allow-empty", "-m", "a")
			at = seed
		}
		gitIn(t, at, "worktree", "add", "-q", "-b", "skein/builder-2", from)
		must(t, os.WriteFile(filepath.Join(from, "b.txt"), []byte("b\n"), 0o600))

		if err := WorktreeMove(t.Context(), from, to); err != nil {
			t.Errorf("%s: %v", kind, err)
			continue
		}
		if b, err := os.ReadFile(filepath.Join(to, "b.txt")); err != nil || string(b) != "b\n" {
			t.Errorf("%s: the work did not move: %q %v", kind, b, err)
		}
		if _, err := os.Stat(from); err == nil {
			t.Errorf("%s: the old folder is still there", kind)
		}
		if got := gitIn(t, to, "symbolic-ref", "HEAD"); got != "refs/heads/skein/builder-2" {
			t.Errorf("%s: the moved worktree is on %q", kind, got)
		}
	}
}
