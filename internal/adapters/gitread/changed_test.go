package gitread

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// writeIn writes a file under dir, making its folders.
func writeIn(t *testing.T, dir, name string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(name+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A clone of an origin whose main holds one file, on the branch skein/agent.
func changedClone(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	origin, clone := filepath.Join(root, "origin.git"), filepath.Join(root, "clone")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "clone", "-q", origin, clone)
	writeIn(t, clone, "README.md")
	gitIn(t, clone, "add", "-A")
	gitIn(t, clone, "commit", "-q", "-m", "seed")
	gitIn(t, clone, "push", "-q", "origin", "HEAD:main")
	gitIn(t, clone, "fetch", "-q", "origin")
	gitIn(t, clone, "remote", "set-head", "origin", "main")
	gitIn(t, clone, "checkout", "-q", "-b", "skein/agent")
	return clone
}

// Changed lists what a push of src lands past the default branch, whatever
// the checked-out branch or its upstream is.
//
// What it costs when this fails: the docs-only landing rule judges the wrong
// commits, and code lands on the default branch with no verdict.
func TestChangedIsWhatAPushOfSrcLandsPastTheDefaultBranch(t *testing.T) {
	clone := changedClone(t)
	// code pushed to the branch's own upstream, then one docs commit
	writeIn(t, clone, "main.go")
	gitIn(t, clone, "add", "-A")
	gitIn(t, clone, "commit", "-q", "-m", "code")
	gitIn(t, clone, "push", "-q", "-u", "origin", "skein/agent")
	writeIn(t, clone, "docs/note.md")
	gitIn(t, clone, "add", "-A")
	gitIn(t, clone, "commit", "-q", "-m", "docs")
	// the old read, from the upstream, sees only the docs
	if got, _ := Outgoing(context.Background(), clone); !slices.Equal(got, []string{"docs/note.md"}) {
		t.Fatalf("the upstream read: %v", got)
	}
	got, err := Changed(context.Background(), clone, "HEAD")
	if err != nil || !slices.Equal(got, []string{"docs/note.md", "main.go"}) {
		t.Errorf("HEAD past main: %v, %v", got, err)
	}
	// a docs-only branch checked out, the code branch pushed by name
	gitIn(t, clone, "checkout", "-q", "-b", "docs-only", "origin/main")
	writeIn(t, clone, "docs/y.md")
	gitIn(t, clone, "add", "-A")
	gitIn(t, clone, "commit", "-q", "-m", "y")
	got, err = Changed(context.Background(), clone, "skein/agent")
	if err != nil || !slices.Equal(got, []string{"docs/note.md", "main.go"}) {
		t.Errorf("a named branch: %v, %v", got, err)
	}
	// code moved into docs: the rename must list both paths, or the push reads as docs only
	gitIn(t, clone, "checkout", "-q", "-b", "moved", "origin/main")
	writeIn(t, clone, "main.go")
	gitIn(t, clone, "add", "-A")
	gitIn(t, clone, "commit", "-q", "-m", "code on main")
	gitIn(t, clone, "push", "-q", "origin", "moved:main")
	gitIn(t, clone, "fetch", "-q", "origin")
	_ = os.MkdirAll(filepath.Join(clone, "docs"), 0o700)
	gitIn(t, clone, "mv", "main.go", "docs/main.go")
	gitIn(t, clone, "commit", "-q", "-m", "move")
	got, err = Changed(context.Background(), clone, "HEAD")
	if err != nil || !slices.Equal(got, []string{"docs/main.go", "main.go"}) {
		t.Errorf("a rename out of code: %v, %v", got, err)
	}
	if _, err := Changed(context.Background(), clone, "nope"); err == nil {
		t.Error("an unknown ref read as no paths")
	}
	if _, err := Changed(context.Background(), clone, "--output=x"); err == nil {
		t.Error("an option read as a ref")
	}
}
