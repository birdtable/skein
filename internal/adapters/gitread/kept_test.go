package gitread

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/runcost"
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

// misses is how many kept clone facts were read with git while f ran.
func misses(f func()) int64 {
	_, was := KeptCounts()
	f()
	_, now := KeptCounts()
	return now - was
}

// A clone's toplevel and lag are read once, and read again without a git
// started while none of its refs, its index, its fetch or its config moves;
// a commit, or a fetch that moves its origin, is read at the next ask. Every
// git a read starts is counted in the process's cost.
//
// What it costs when this fails: every round of a fleet starts a dozen git
// processes for its roster clone though nothing in it moved, the forks the
// 14 Dec watch found at the top of a busy worker's stack; or a roster a
// person pushed to reads as in step.
func TestAClonesLagIsReadAgainOnlyWhenItsGitFilesMove(t *testing.T) {
	t.Parallel()
	clone, seed := behindClone(t, 1)
	agedBack(t, filepath.Dir(clone))
	ctx := context.Background()
	var first Lag
	was := runcost.Read(nil)
	if n := misses(func() {
		top, err := KeptToplevel(ctx, clone)
		if err != nil || !sameDir(top, clone) {
			t.Fatalf("toplevel: %q %v", top, err)
		}
		if first, err = KeptLag(ctx, clone); err != nil {
			t.Fatal(err)
		}
	}); n != 2 {
		t.Fatalf("the first read read %d facts with git, want 2", n)
	}
	if runcost.Read(nil).Since(was).Children == 0 {
		t.Fatal("the first read's git was not counted in the process's cost")
	}
	if first.Behind != 1 {
		t.Fatalf("a clone 1 behind reads %+v", first)
	}
	if n := misses(func() {
		for range 3 {
			if _, err := KeptToplevel(ctx, clone); err != nil {
				t.Fatal(err)
			}
			if l, err := KeptLag(ctx, clone); err != nil || l.Behind != 1 {
				t.Fatalf("a kept lag reads %+v %v", l, err)
			}
		}
	}); n != 0 {
		t.Errorf("three reads with nothing moved read %d facts with git", n)
	}

	_ = os.WriteFile(filepath.Join(seed, "skein.toml"), []byte("cap = 7\n"), 0o600)
	gitIn(t, seed, "commit", "-q", "-am", "cap 7")
	gitIn(t, seed, "push", "-q", "origin", "main")
	if err := Fetch(ctx, clone); err != nil {
		t.Fatal(err)
	}
	if l, err := KeptLag(ctx, clone); err != nil || l.Behind != 2 {
		t.Errorf("a fetch that moved origin reads %+v %v, want 2 behind", l, err)
	}

	gitIn(t, clone, "merge", "-q", "--ff-only", "origin/main")
	if l, err := KeptLag(ctx, clone); err != nil || l.Behind != 0 {
		t.Errorf("a fast-forward reads %+v %v, want in step", l, err)
	}
}
