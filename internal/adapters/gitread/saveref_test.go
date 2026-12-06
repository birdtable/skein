package gitread

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// gatedClone is a clone of a bare origin with one commit, whose pre-push
// hook is a gate that refuses every push to a branch, refs/heads/…, and
// lets any other ref through: the repo G-520's agents met.
func gatedClone(t *testing.T) (clone, origin string) {
	t.Helper()
	root := t.TempDir()
	origin, clone = filepath.Join(root, "origin.git"), filepath.Join(root, "clone")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "clone", "-q", origin, clone)
	writeIn(t, clone, "a.txt")
	gitIn(t, clone, "add", ".")
	gitIn(t, clone, "commit", "-q", "-m", "a")
	gate := "#!/bin/sh\nwhile read local lsha remote rsha; do\n  case \"$remote\" in refs/heads/*) echo \"the gate refuses $remote\" >&2; exit 1;; esac\ndone\nexit 0\n"
	write(t, filepath.Join(clone, ".git", "hooks", "pre-push"), gate, 0o700)
	return clone, origin
}

// agentPush is the agent's own push, with its own git and its hooks on, as
// a stand-down runs it: the gate's answer is the push's.
func agentPush(t *testing.T, clone, refspec string) error {
	t.Helper()
	c := exec.Command("git", "-C", clone, "push", "-q", "origin", refspec) //nolint:noctx,gosec // the test's own repository and refspec
	c.Env = testkit.Clean(os.Environ())
	out, err := c.CombinedOutput()
	if err != nil && !strings.Contains(string(out), "the gate refuses") {
		t.Fatalf("git push %s failed, and not at the gate: %v\n%s", refspec, err, out)
	}
	return err
}

// A save ref is where a stand-down's work goes past a pre-push gate that
// guards the branches (G-520): the agent's push of HEAD to it goes through
// the gate, which lets it by, and SavedAt reads it as holding HEAD; a push
// to a branch is refused at the gate and saves nothing. SavedAt is false
// once HEAD moves past what the ref holds, and a read it cannot take is an
// error, never a false.
//
// What it costs when this fails: a stand-down that saved its work is told
// it has not and pushes again, or one the gate refused is taken as saved
// and its worktree goes with unpushed commits.
func TestSaveRef(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clone, origin := gatedClone(t)
	const save = "refs/skein/save/builder-2"

	if err := agentPush(t, clone, "HEAD:refs/heads/main"); err == nil {
		t.Fatal("the gate let a push to a branch through: the fixture proves nothing")
	}
	if ok, err := SavedAt(ctx, clone, "refs/heads/main"); err != nil || ok {
		t.Errorf("SavedAt the branch the gate refused = %v, %v; want false", ok, err)
	}

	if err := agentPush(t, clone, "HEAD:"+save); err != nil {
		t.Fatalf("the gate refused the save ref's push: %v", err)
	}
	if ok, err := SavedAt(ctx, clone, save); err != nil || !ok {
		t.Errorf("SavedAt %s after its push = %v, %v; want true", save, ok, err)
	}
	if ok, err := SavedAt(ctx, clone, "refs/skein/save/hub"); err != nil || ok {
		t.Errorf("SavedAt another agent's save ref = %v, %v; want false", ok, err)
	}

	writeIn(t, clone, "b.txt")
	gitIn(t, clone, "add", ".")
	gitIn(t, clone, "commit", "-q", "-m", "b")
	if ok, err := SavedAt(ctx, clone, save); err != nil || ok {
		t.Errorf("SavedAt %s with a commit since = %v, %v; want false", save, ok, err)
	}

	if _, err := SavedAt(ctx, clone, "skein/save/builder-2"); err == nil {
		t.Error("SavedAt took a ref that is not a full name")
	}
	if err := os.RemoveAll(origin); err != nil {
		t.Fatal(err)
	}
	if ok, err := SavedAt(ctx, clone, save); err == nil {
		t.Errorf("SavedAt with the origin gone = %v and no error; want the read unread", ok)
	}
}
