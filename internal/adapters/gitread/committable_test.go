package gitread

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What a commit here depends on is read from a repo with and without a commit,
// on its main branch and off it, with a path staged and with a merge under way.
//
// What it costs when this fails: the app offers to commit on a feature branch,
// in the middle of a merge or beside what a person staged.
func TestWhatACommitDependsOnIsRead(t *testing.T) {
	t.Parallel()
	top := isolate.TempDir(t)
	gitIn(t, top, "init", "-q", "-b", "main")
	gitIn(t, top, "config", "user.name", "Ada")
	gitIn(t, top, "config", "user.email", "ada@example.com")
	read := func() Committable {
		t.Helper()
		c, err := ReadCommittable(t.Context(), top)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := read(); c.Branch != "main" || c.Main != "main" || c.Head != "" || c.Underway != "" || c.Staged != 0 {
		t.Errorf("with no commit yet it reads %+v", c)
	}
	if err := os.WriteFile(filepath.Join(top, "a b.txt"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, top, "add", ".")
	if c := read(); c.Staged != 1 {
		t.Errorf("one staged reads %d", c.Staged)
	}
	gitIn(t, top, "commit", "-q", "-m", "one")
	gitIn(t, top, "checkout", "-q", "-b", "feature")
	if err := os.WriteFile(filepath.Join(top, ".git", "MERGE_HEAD"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c := read(); c.Branch != "feature" || c.Main != "main" || c.Head == "" || c.Underway != "a merge" || c.Staged != 0 {
		t.Errorf("on a feature branch in a merge it reads %+v", c)
	}
	for path, want := range map[string]bool{"a b.txt": false, "skein.toml": true} {
		if got, err := Untouched(t.Context(), top, []string{path}); err != nil || got != want {
			t.Errorf("%s untouched: %t, %v", path, got, err)
		}
	}
	if err := os.Remove(filepath.Join(top, "a b.txt")); err != nil {
		t.Fatal(err)
	}
	if got, err := Untouched(t.Context(), top, []string{"a b.txt"}); err != nil || got {
		t.Errorf("a file a person deleted is untouched: %t, %v", got, err)
	}
}
