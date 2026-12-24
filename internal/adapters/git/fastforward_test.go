package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/workspace"
)

// behind is a clone of an origin whose main gained a commit after the
// clone was made and fetched, and the commit the clone's HEAD is at.
func behind(t *testing.T) (clone, head string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	origin, seed := filepath.Join(root, "fleet.git"), filepath.Join(root, "seed")
	clone = filepath.Join(root, "fleet")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "clone", "-q", origin, seed)
	_ = os.WriteFile(filepath.Join(seed, "skein.toml"), []byte("cap = 1\n"), 0o600)
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "a roster")
	gitIn(t, seed, "push", "-q", "origin", "main")
	gitIn(t, root, "clone", "-q", origin, clone)
	_ = os.WriteFile(filepath.Join(seed, "skein.toml"), []byte("cap = 2\n"), 0o600)
	gitIn(t, seed, "commit", "-q", "-am", "the cap is 2")
	gitIn(t, seed, "push", "-q", "origin", "main")
	gitIn(t, clone, "fetch", "-q", "origin")
	return clone, gitIn(t, clone, "rev-parse", "HEAD")
}

// #657: a fast-forward
// is git merge --ff-only of the default branch, and nothing else (that no
// hook runs is TestARepositorysHooksRunInNoWrite's); a branch that reads as
// an option is refused. It
// never runs while another git holds the clone's index.lock: it tries once,
// says ErrLocked, and leaves the lock and the checkout as they are, for a
// later round; it never removes the lock, and never waits (#663's review).
// Once the lock is gone it fast-forwards, with no merge commit.
//
// What it costs when this fails: skein's fast-forward makes a merge commit,
// moves a checkout another git is writing, removes a lock a running git
// holds, or holds the project's round while it waits for one.
func TestAFastForwardLeavesAnotherGitsLockAndNeverRemovesIt(t *testing.T) {
	argv, err := FastForwardArgv("/r/fleet", "main")
	if err != nil || strings.Join(argv, " ") != "git -C /r/fleet merge --ff-only --no-overwrite-ignore --quiet refs/remotes/origin/main" {
		t.Errorf("the command line: %q %v", argv, err)
	}
	for _, bad := range []string{"", "-x", "--upload-pack=x", "a..b"} {
		if _, err := FastForwardArgv("/r/fleet", bad); err == nil {
			t.Errorf("branch %q was taken", bad)
		}
	}

	clone, head := behind(t)
	ctx := context.Background()
	lock := filepath.Join(clone, ".git", "index.lock")
	if err := os.WriteFile(lock, []byte("another git's"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A run that waited for the lock would end on the context's deadline, not on ErrLocked.
	held, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := (Writer{}).FastForward(held, clone, "main", lock); !errors.Is(err, workspace.ErrLocked) || !strings.Contains(err.Error(), "another git holds "+lock) {
		t.Errorf("a held lock: %v", err)
	}
	if b, err := os.ReadFile(lock); err != nil || string(b) != "another git's" { //nolint:gosec // the test's own lock
		t.Errorf("the lock was touched: %q %v", b, err)
	}
	if now := gitIn(t, clone, "rev-parse", "HEAD"); now != head {
		t.Errorf("the clone moved under a held lock: %s, was %s", now, head)
	}

	_ = os.Remove(lock) // the other git ends, and takes its lock out
	if err := (Writer{}).FastForward(ctx, clone, "main", lock); err != nil {
		t.Fatalf("a fast-forward once the lock went: %v", err)
	}
	if now, want := gitIn(t, clone, "rev-parse", "HEAD"), gitIn(t, clone, "rev-parse", "origin/main"); now != want {
		t.Errorf("HEAD %s, want origin/main %s", now, want)
	}
	if b, _ := os.ReadFile(filepath.Join(clone, "skein.toml")); string(b) != "cap = 2\n" { //nolint:gosec // the test's own clone
		t.Errorf("the roster after the fast-forward: %q", b)
	}
	if n := gitIn(t, clone, "rev-list", "--count", "--merges", "HEAD"); n != "0" {
		t.Errorf("%s merge commits made, want none", n)
	}
}

// A fast-forward is refused where the new commits write over a file the clone
// ignores, names it, and leaves it and the checkout as they are.
func TestAFastForwardOverwritesNoIgnoredFile(t *testing.T) {
	t.Parallel()
	clone, head := behind(t)
	seed := filepath.Join(filepath.Dir(clone), "seed")
	_ = os.WriteFile(filepath.Join(seed, "notes.local"), []byte("origin's\n"), 0o600)
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "notes are tracked")
	gitIn(t, seed, "push", "-q", "origin", "main")
	gitIn(t, clone, "fetch", "-q", "origin")
	_ = os.WriteFile(filepath.Join(clone, ".git", "info", "exclude"), []byte("notes.local\n"), 0o600)
	mine := filepath.Join(clone, "notes.local")
	if err := os.WriteFile(mine, []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := (Writer{}).FastForward(context.Background(), clone, "main", filepath.Join(clone, ".git", "index.lock"))
	if err == nil || !strings.Contains(err.Error(), "notes.local") {
		t.Errorf("a fast-forward over an ignored file: %v", err)
	}
	if b, _ := os.ReadFile(mine); string(b) != "mine\n" {
		t.Errorf("the ignored file: %q", b)
	}
	if now := gitIn(t, clone, "rev-parse", "HEAD"); now != head {
		t.Errorf("the clone moved: %s, was %s", now, head)
	}
}
