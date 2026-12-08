package gitread

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fetch of a clone with a submodule checked out brings the clone's own
// commits and leaves the submodule as it is.
//
// What it costs when this fails: reading the phase fetches a repository
// nobody asked skein to read.
func TestAFetchDoesNotRecurseIntoASubmodule(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	at := func(name string) string { return filepath.Join(root, name) }
	push := func(seed, file string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(seed, file), []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
		gitIn(t, seed, "add", file)
		gitIn(t, seed, "commit", "-q", "-m", file)
		gitIn(t, seed, "push", "-q", "origin", "main")
		return gitIn(t, seed, "rev-parse", "HEAD")
	}
	for _, name := range []string{"sub", "super"} {
		gitIn(t, root, "init", "-q", "--bare", "-b", "main", at(name+".git"))
		gitIn(t, root, "clone", "-q", at(name+".git"), at(name+"-seed"))
		push(at(name+"-seed"), "a")
	}
	// a submodule from a folder is one git adds only when told to
	gitIn(t, at("super-seed"), "-c", "protocol.file.allow=always", "submodule", "add", "-q", at("sub.git"), "sub")
	push(at("super-seed"), "b")
	gitIn(t, root, "-c", "protocol.file.allow=always", "clone", "-q", "--recurse-submodules", at("super.git"), at("clone"))

	moved := push(at("sub-seed"), "c")
	gitIn(t, at("super-seed")+"/sub", "pull", "-q", "origin", "main")
	gitIn(t, at("super-seed"), "add", "sub")
	top := push(at("super-seed"), "d")

	if err := Fetch(context.Background(), at("clone")); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, at("clone"), "rev-parse", "origin/main"); got != top {
		t.Errorf("the clone's origin/main is %s, want %s", got, top)
	}
	held := gitIn(t, filepath.Join(at("clone"), "sub"), "cat-file", "--batch-all-objects", "--batch-check=%(objectname)")
	if strings.Contains(held, moved) {
		t.Error("the submodule's new commit was fetched")
	}
}
