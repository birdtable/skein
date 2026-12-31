package gitread

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/fingerprint"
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
	// A commit or merge would start git's maintenance in the background,
	// whose lock file comes and goes while agedBack walks .git.
	gitIn(t, clone, "config", "maintenance.auto", "false")
	must(t, os.WriteFile(filepath.Join(clone, "skein.toml"), []byte("cap = 1\n"), 0o600))
	must(t, os.MkdirAll(filepath.Join(clone, "hooks"), 0o700))
	must(t, os.WriteFile(filepath.Join(clone, "hooks", "pre-push"), []byte("# a hook\n"), 0o600))
	gitIn(t, clone, "add", "skein.toml")
	gitIn(t, clone, "commit", "-q", "-m", "a")
	gitIn(t, clone, "commit", "-q", "--allow-empty", "-m", "b")
	gitIn(t, clone, "add", "hooks")
	gitIn(t, clone, "commit", "-q", "-m", "hooks")
	gitIn(t, clone, "update-ref", "refs/remotes/origin/main", "HEAD~1")
	gitIn(t, clone, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	fetched := gitIn(t, clone, "rev-parse", "HEAD")
	gitIn(t, clone, "reset", "-q", "--hard", "HEAD~2")
	must(t, os.WriteFile(filepath.Join(clone, ".git", "FETCH_HEAD"), nil, 0o600)) // a clone fetched before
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
// while none of its refs, its index or its config moves, a fetch that
// brought nothing included; a fetch that moved origin, and a fast-forward,
// are read at the next ask. Every git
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
	// a fetch that brought nothing rewrites FETCH_HEAD alone: the round's
	// own fetch of its roster clone must not make every fact read again
	must(t, os.WriteFile(filepath.Join(clone, ".git", "FETCH_HEAD"), []byte("0000000000000000000000000000000000000000\t\tbranch 'main' of origin\n"), 0o600))
	if n := misses(func() { read() }); n != 0 {
		t.Errorf("a fetch that brought nothing read %d facts with git again", n)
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

// A fetch that brought nothing, a real one against its origin, leaves what
// the round keeps of its clone kept: its toplevel, its lag and the branch
// the fetch names are read again only once a ref moves. A fetch that moved
// origin is read at the next ask.
//
// What it costs when this fails: the watch's fetch of its roster clone makes
// every safety round of an idle fleet start about fifteen git processes,
// as 16 Dec's idle fleets did.
func TestAFetchThatBroughtNothingKeepsTheClonesFacts(t *testing.T) { //nolint:paralleltest // serial: it counts the process's kept git reads, which a test beside it adds to
	clone, seed := behindClone(t, 0)
	agedBack(t, clone)
	ctx := context.Background()
	read := func() Lag {
		t.Helper()
		if _, err := KeptToplevel(ctx, clone); err != nil {
			t.Fatal(err)
		}
		l, err := KeptLag(ctx, clone)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	must(t, Fetch(ctx, clone))
	read()
	was := runcost.Read(nil)
	if n := misses(func() {
		must(t, Fetch(ctx, clone))
		if l := read(); l.Behind != 0 {
			t.Errorf("in step, read %+v", l)
		}
	}); n != 0 {
		t.Errorf("a fetch that brought nothing, and the reads after it, read %d facts with git again", n)
	}
	if started := runcost.Read(nil).Since(was).Starts; started["git fetch"] != 1 || started["git for-each-ref"] != 0 || started["git status"] != 0 {
		t.Errorf("a fetch whose refs stand, and the kept reads after it, started %v: want the fetch, and no read of the branch it names or of the clone's status", started)
	}
	must(t, os.WriteFile(filepath.Join(seed, "skein.toml"), []byte("cap = 9\n"), 0o600))
	gitIn(t, seed, "commit", "-q", "-am", "cap 9")
	gitIn(t, seed, "push", "-q", "origin", "main")
	must(t, Fetch(ctx, clone))
	if l := read(); l.Behind != 1 {
		t.Errorf("a fetch that moved origin reads %+v, want one behind", l)
	}
}

// A file removed while a kept fact is read, from a folder the print does not
// hold, is not read as never there: the fact is read again.
//
// What it costs when this fails: a setting or a ref removed during a read
// leaves the old answer kept for as long as it stays away.
func TestAFactIsNotKeptWhereAFileWasRemovedAsItWasRead(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	dir, other := filepath.Join(root, "dir"), filepath.Join(root, "else", "config")
	must(t, os.MkdirAll(dir, 0o700))
	must(t, os.MkdirAll(filepath.Dir(other), 0o700))
	must(t, os.WriteFile(other, []byte("x"), 0o600))
	agedBack(t, root)
	var k fingerprint.Kept[string, int]
	reads := 0
	for range 2 {
		_, err := keptIn(&k, "test", dir, dir, []string{other}, func() (int, error) {
			if reads++; reads == 1 {
				must(t, os.Remove(other))
			}
			return reads, nil
		})
		must(t, err)
	}
	if reads != 2 {
		t.Errorf("read %d times, want 2: the fact read as the file went was kept", reads)
	}
}
