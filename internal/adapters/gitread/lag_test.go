package gitread

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// behindClone is a clone of a bare origin whose main gained n commits to
// skein.toml since the clone was made and fetched, so the clone's checkout
// is n behind origin/main and knows it.
func behindClone(t *testing.T, n int) (clone, seed string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	seed, clone = filepath.Join(root, "seed"), filepath.Join(root, "clone")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "clone", "-q", origin, seed)
	_ = os.WriteFile(filepath.Join(seed, "skein.toml"), []byte("cap = 1\n"), 0o600)
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "a")
	gitIn(t, seed, "push", "-q", "origin", "main")
	gitIn(t, root, "clone", "-q", origin, clone)
	for i := range n {
		_ = os.WriteFile(filepath.Join(seed, "skein.toml"), []byte("cap = "+string(rune('2'+i))+"\n"), 0o600)
		gitIn(t, seed, "commit", "-q", "-am", "cap "+string(rune('2'+i)))
	}
	gitIn(t, seed, "push", "-q", "origin", "main")
	if err := Fetch(context.Background(), clone); err != nil {
		t.Fatal(err)
	}
	return clone, seed
}

// A clone's checkout is read against origin's default branch, as
// last fetched: how many commits behind and ahead, the branch it has out,
// and the tracked paths it has changed (untracked files are not counted).
// Its folder's repository is found from a file inside it. It only reads.
//
// What it costs when this fails: a roster clone a day behind its origin is
// read as current, and the commits a person pushed to it never apply.
func TestAClonesLagBehindItsOriginIsRead(t *testing.T) {
	clone, _ := behindClone(t, 2)
	ctx := context.Background()
	top, err := Toplevel(ctx, clone)
	if err != nil || !sameDir(top, clone) {
		t.Fatalf("toplevel: %q %v, want %s", top, err, clone)
	}
	l, err := LagOf(ctx, clone)
	if err != nil {
		t.Fatal(err)
	}
	if l.Default != "main" || l.Branch != "main" || l.Behind != 2 || l.Ahead != 0 || len(l.Dirty) != 0 || !l.FastForward() {
		t.Errorf("a clean clone 2 behind: %+v", l)
	}
	if len(l.Commits) != 2 || !strings.Contains(l.Commits[0], "cap 3") || !strings.Contains(l.Commits[1], "cap 2") {
		t.Errorf("the commits it is behind, newest first: %q", l.Commits)
	}

	_ = os.WriteFile(filepath.Join(clone, "notes.txt"), []byte("untracked"), 0o600)
	if l, err := LagOf(ctx, clone); err != nil || len(l.Dirty) != 0 || !l.FastForward() {
		t.Errorf("an untracked file is not a change: %+v %v", l, err)
	}
	_ = os.WriteFile(filepath.Join(clone, "skein.toml"), []byte("cap = 9\n"), 0o600)
	l, err = LagOf(ctx, clone)
	if err != nil || !slices.Equal(l.Dirty, []string{"skein.toml"}) || l.FastForward() || !strings.Contains(l.Why(), "skein.toml is changed and not committed") {
		t.Errorf("a changed skein.toml: %+v %v %q", l, err, l.Why())
	}
	gitIn(t, clone, "checkout", "-q", "--", "skein.toml")

	gitIn(t, clone, "commit", "-q", "--allow-empty", "-m", "local")
	l, err = LagOf(ctx, clone)
	if err != nil || l.Behind != 2 || l.Ahead != 1 || !l.Diverged() || l.FastForward() || !strings.Contains(l.Why(), "it has diverged from origin/main, with 1 commit of its own") || len(l.Obstacles()) != 0 {
		t.Errorf("a diverged clone: %+v %v %q", l, err, l.Why())
	}
	gitIn(t, clone, "checkout", "-q", "-b", "side")
	if l, err := LagOf(ctx, clone); err != nil || l.Branch != "side" || l.FastForward() || !strings.Contains(l.Why(), "it has side checked out, not main") {
		t.Errorf("another branch: %+v %v %q", l, err, l.Why())
	}
	if _, err := LagOf(ctx, t.TempDir()); err == nil || errors.Is(err, ErrNoDefault) {
		t.Errorf("a folder outside any repository: %v", err)
	}
	if _, err := Toplevel(ctx, t.TempDir()); !errors.Is(err, ErrNotARepo) {
		t.Errorf("toplevel of a folder in no repository: %v", err)
	}
	gitIn(t, clone, "checkout", "-q", "main")
	gitIn(t, clone, "checkout", "-q", "--detach")
	if l, err := LagOf(ctx, clone); err != nil || l.Branch != "" || l.FastForward() || !strings.Contains(l.Why(), "its HEAD is detached") {
		t.Errorf("a detached HEAD: %+v %v %q", l, err, l.Why())
	}
	gitIn(t, clone, "remote", "set-head", "origin", "--delete")
	if _, err := LagOf(ctx, clone); !errors.Is(err, ErrNoDefault) {
		t.Errorf("no origin/HEAD: %v", err)
	}
	gitIn(t, clone, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/gone")
	if _, err := LagOf(ctx, clone); err == nil || errors.Is(err, ErrNoDefault) {
		t.Errorf("an origin/HEAD naming a branch that is not there is a failed reading: %v", err)
	}
}

// sameDir is whether a and b are one folder through their links.
func sameDir(a, b string) bool {
	ra, _ := filepath.EvalSymlinks(a)
	rb, _ := filepath.EvalSymlinks(b)
	return ra != "" && ra == rb
}

// A roster clone whose remote can't be reached is tried once
// an age, not at every round: a failed fetch counts as a try, as a fetch
// that worked does.
//
// What it costs when this fails: offline, every round of the watch waits
// out two fetch timeouts before it reads its roster again.
func TestAFailedFetchIsNotTriedAgainWithinItsAge(t *testing.T) {
	clone, _ := behindClone(t, 1)
	ctx := context.Background()
	gitIn(t, clone, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
	now := time.Now()
	if err := FetchUnlessTried(ctx, clone, time.Minute, now.Add(2*time.Minute)); err == nil {
		t.Fatal("a fetch of a remote that is gone worked")
	}
	if err := FetchUnlessTried(ctx, clone, time.Minute, time.Now()); err != nil {
		t.Errorf("a second try within the age: %v, want none", err)
	}
	if err := FetchUnlessTried(ctx, clone, time.Minute, time.Now().Add(2*time.Minute)); err == nil {
		t.Error("a try past the age was skipped")
	}
}
