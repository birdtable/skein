package gitread

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// agedBack sets every file and folder under root an hour back, so a print
// taken of them is settled.
func agedBack(t *testing.T, root string) {
	t.Helper()
	then := time.Now().Add(-time.Hour)
	err := filepath.WalkDir(root, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, then, then)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// refClone is a repository whose origin is only refs: origin/main one
// commit ahead of the checkout and origin/HEAD naming it, so its lag reads
// one behind with no remote to fetch from; every file an hour old. move
// points origin/main one commit further, at a commit that brings hooks/, as
// a fetch that brought it would.
func refClone(t *testing.T) (clone string, move func()) {
	t.Helper()
	clone = isolate.TempDir(t)
	gitIn(t, clone, "init", "-q", "-b", "main")
	must(t, os.WriteFile(filepath.Join(clone, "skein.toml"), []byte("cap = 1\n"), 0o600))
	must(t, os.MkdirAll(filepath.Join(clone, "hooks"), 0o700))
	must(t, os.WriteFile(filepath.Join(clone, "hooks", "pre-push"), []byte("#!/bin/sh\n"), 0o600))
	gitIn(t, clone, "add", "skein.toml")
	gitIn(t, clone, "commit", "-q", "-m", "a")
	gitIn(t, clone, "commit", "-q", "--allow-empty", "-m", "b")
	gitIn(t, clone, "add", "hooks")
	gitIn(t, clone, "commit", "-q", "-m", "hooks")
	gitIn(t, clone, "update-ref", "refs/remotes/origin/main", "HEAD~1")
	gitIn(t, clone, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	fetched := gitIn(t, clone, "rev-parse", "HEAD")
	gitIn(t, clone, "reset", "-q", "--hard", "HEAD~2")
	agedBack(t, clone)
	return clone, func() {
		t.Helper()
		gitIn(t, clone, "update-ref", "refs/remotes/origin/main", fetched)
	}
}

// misses is how many kept clone facts were read with git while f ran.
func misses(f func()) int64 {
	_, was := KeptCounts()
	f()
	_, now := KeptCounts()
	return now - was
}

// What a round reads of a clone again and again, its toplevel and lag and
// what decides its hooks (its default branch, the hooks folder on it, where
// git runs hooks from), is read once and read again without a git started
// while none of its refs, its index, its fetch or its config moves; a fetch
// that moved origin, and a fast-forward, are read at the next ask. Every git
// a read starts is counted in the process's cost.
//
// What it costs when this fails: every round of a fleet starts a dozen git
// processes for its roster clone and about nine for each repo's hooks though
// nothing in them moved, the forks the 14 Dec watch found at the top of a
// busy worker's stack; or a roster a person pushed to reads as in step.
func TestAClonesKeptGitFactsAreReadAgainOnlyWhenItsGitFilesMove(t *testing.T) { //nolint:paralleltest // serial: it counts the process's kept git reads, which a test beside it adds to
	clone, move := refClone(t)
	ctx := context.Background()
	arm := ArmReads{Home: isolate.TempDir(t)}
	read := func() (Lag, string, string) {
		t.Helper()
		top, err := KeptToplevel(ctx, clone)
		if err != nil || !sameDir(top, clone) {
			t.Fatalf("toplevel: %q %v", top, err)
		}
		l, err := KeptLag(ctx, clone)
		if err != nil {
			t.Fatal(err)
		}
		name, _, err := arm.Default(ctx, clone)
		if err != nil {
			t.Fatal(err)
		}
		on, err := arm.HooksOnRef(ctx, clone, "refs/remotes/"+name, []string{"hooks", ".githooks"})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := arm.PointsArmed(ctx, clone); err != nil {
			t.Fatal(err)
		}
		return l, name, on
	}
	was := runcost.Read(nil)
	if n := misses(func() {
		if l, name, on := read(); l.Behind != 1 || name != "origin/main" || on != "" {
			t.Fatalf("the first read: %+v %q %q", l, name, on)
		}
	}); n != 5 {
		t.Fatalf("the first read read %d facts with git, want 5", n)
	}
	if runcost.Read(nil).Since(was).Children == 0 {
		t.Fatal("the first read's git was not counted in the process's cost")
	}
	if n := misses(func() {
		for range 3 {
			if l, _, on := read(); l.Behind != 1 || on != "" {
				t.Fatalf("a kept read: %+v %q", l, on)
			}
		}
	}); n != 0 {
		t.Errorf("three reads with nothing moved read %d facts with git", n)
	}

	move()
	if l, _, on := read(); l.Behind != 2 || on != "hooks" {
		t.Errorf("a fetch that moved origin and brought hooks/ reads %+v %q", l, on)
	}
	gitIn(t, clone, "merge", "-q", "--ff-only", "origin/main")
	if l, err := KeptLag(ctx, clone); err != nil || l.Behind != 0 {
		t.Errorf("a fast-forward reads %+v %v, want in step", l, err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
