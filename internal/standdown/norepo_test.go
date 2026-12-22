package standdown

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-gitrun/gitenv/gittest"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A folder skein made for a throwaway closes where it holds no repository,
// and is refused where it holds one git did not read: a bare one, one of a
// format git does not know, one another user owns, and one whose clone is
// gone. git gives gitrun one answer for all of them, so the folder is asked.
//
// What it costs when this fails: a close takes a repository nobody could
// read for an empty folder, and the work in it is lost (R3); or no
// throwaway folder outside git ever closes.
//
// Serial: the stand-in git is put on PATH with t.Setenv.
func TestAMadeFolderClosesOnlyWhereItHoldsNoRepository(t *testing.T) {
	root := isolate.TempDir(t)
	folder := func(name string) string {
		t.Helper()
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	bare := folder("bare")
	gittest.InitBare(t, bare)
	format := folder("format")
	gittest.Init(t, format)
	gittest.SetConfig(t, format, "core.repositoryformatversion", "99")
	gone := folder("gone")
	if err := os.WriteFile(filepath.Join(gone, ".git"), []byte("gitdir: "+filepath.ToSlash(filepath.Join(root, "no-such-clone"))+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	below := filepath.Join(format, "below")
	if err := os.Mkdir(below, 0o700); err != nil {
		t.Fatal(err)
	}
	owned := folder("owned")
	gittest.Init(t, owned)

	if got, _ := UnsavedIn(t.Context(), folder("plain"), true, gitread.Read); got != "" {
		t.Errorf("a folder that never was a repository is refused: %q", got)
	}
	refused := func(what, dir string) {
		t.Helper()
		if got, _ := UnsavedIn(t.Context(), dir, true, gitread.Read); !strings.Contains(got, "could not be read") {
			t.Errorf("%s: %q, want the close refused as unread", what, got)
		}
	}
	refused("a bare repository", bare)
	refused("a repository of a format git does not know", format)
	refused("a folder below one", below)
	refused("a worktree whose clone is gone", gone)

	// what git answers in a repository another user owns: no test account
	// can give a folder away on every system
	bin := isolate.TempDir(t)
	fake.Program(t, bin, "git",
		fake.When("* version", fake.Out("git version 2.55.0\n")),
		fake.When("* config --list --show-scope -z", fake.Out("global\x00core.pager\nless\x00")),
		fake.Err("fatal: detected dubious ownership in repository\n"), fake.Exit(128))
	t.Setenv("PATH", bin)
	refused("a repository another user owns", owned)
	if got, _ := UnsavedIn(t.Context(), filepath.Join(root, "plain"), true, gitread.Read); got != "" {
		t.Errorf("control: under the same git a plain folder is refused: %q", got)
	}
}
