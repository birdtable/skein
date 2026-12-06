package gitread

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// #334: a fetch stopped by a ref lock nobody holds fails every time, and the
// failure is kept where status, doctor and the brief read it: the lock named,
// the lock left where it is, and the record gone with the next fetch that
// works.
//
// What it costs when this fails: a project's clone stops syncing, the roster
// and the phase run two days old, and nothing says so.
func TestAFetchStoppedByALeftLockIsKeptAndTheLockIsNotRemoved(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	origin, seed, clone := filepath.Join(root, "origin.git"), filepath.Join(root, "seed"), filepath.Join(root, "clone")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "clone", "-q", origin, seed)
	_ = os.WriteFile(filepath.Join(seed, "a"), []byte("a"), 0o600)
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "a")
	gitIn(t, seed, "push", "-q", "origin", "main")
	gitIn(t, root, "clone", "-q", origin, clone)

	ctx := context.Background()
	if err := Fetch(ctx, clone); err != nil {
		t.Fatal(err)
	}
	if _, ok := ReadFetchFailure(clone); ok {
		t.Fatal("a fetch that worked left a failure")
	}

	// a fetch killed mid-write left this, and origin has moved on since
	lock := filepath.Join(clone, ".git", "refs", "remotes", "origin", "main.lock")
	onDisk, err := filepath.EvalSymlinks(filepath.Dir(lock)) // git says the path as the disk has it
	if err != nil {
		t.Fatal(err)
	}
	named := filepath.Join(onDisk, "main.lock")
	if err := os.WriteFile(lock, []byte("0123456789012345678901234567890123456789\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(seed, "b"), []byte("b"), 0o600)
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "b")
	gitIn(t, seed, "push", "-q", "origin", "main")

	err = Fetch(ctx, clone)
	if err == nil {
		t.Fatal("a fetch past a left lock worked")
	}
	f, ok := ReadFetchFailure(clone)
	if !ok {
		t.Fatalf("the fetch failed (%v) and nothing kept it", err)
	}
	if f.Lock != named || !strings.Contains(f.Err, "main.lock") {
		t.Errorf("the failure names lock %q, err %q; want %s", f.Lock, f.Err, named)
	}
	if !strings.Contains(f.Line(clone), named) || !strings.Contains(f.Line(clone), "a person removes it") {
		t.Errorf("the line does not name the lock and leave it to a person: %s", f.Line(clone))
	}
	if _, err := os.Stat(lock); err != nil {
		t.Errorf("skein removed a lock it did not take: %v", err)
	}

	// failing again keeps when it began failing
	if err := Fetch(ctx, clone); err == nil {
		t.Fatal("the second fetch past the lock worked")
	}
	if again, _ := ReadFetchFailure(clone); !again.At.Equal(f.At) { //nolint:errcheck // the record is there, read above
		t.Errorf("failing since %v, then %v", f.At, again.At)
	}

	// a person removes the lock, and the next fetch forgets the failure
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := Fetch(ctx, clone); err != nil {
		t.Fatalf("a fetch with the lock gone: %v", err)
	}
	if f, ok := ReadFetchFailure(clone); ok {
		t.Errorf("a fetch that worked left the failure: %+v", f)
	}
}
