package isolate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Test (Refs #896), on a TMPDIR reached through a link made here
// by hand, as a Mac's /tmp is /private/tmp: a folder from t.TempDir() is
// spelt through the link, so code that follows links (registry.Register,
// confine.Resolve) prints a path the test never wrote, which is how three
// drain proofs went red; a folder from TempDir is spelt with its links
// followed, so the code's path and the test's are one string.
//
// What it costs when this fails: a test written on the helper still compares
// a path through a link with one past it, and goes red on the Mac's proof
// while every seat, whose TMPDIR is under no link, sees it green.
func TestTempDirIsTheFolderPastTheLinkTMPDIRSitsUnder(t *testing.T) {
	raw := t.TempDir()
	base, err := filepath.EvalSymlinks(raw)
	if err != nil {
		t.Fatal(err)
	}
	target, link := filepath.Join(base, "real"), filepath.Join(base, "link")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Run("under the link", func(t *testing.T) {
		// Set before this subtest's first temp folder. Which variables name the
		// temp folder differs by system, so each one holding it now moves, and
		// TMPDIR too, which Unix reads and need not have set.
		was := filepath.Dir(filepath.Dir(raw)) // the temp folder raw is in
		for _, kv := range os.Environ() {      // not a child's environment
			if name, v, _ := strings.Cut(kv, "="); name != "" && filepath.Clean(v) == was {
				t.Setenv(name, link)
			}
		}
		t.Setenv("TMPDIR", link)
		followed := func(p string) string {
			r, err := filepath.EvalSymlinks(p) // as the code under test reads a folder
			if err != nil {
				t.Fatal(err)
			}
			return r
		}
		bare := t.TempDir()
		if !strings.HasPrefix(bare, link) || followed(bare) == bare {
			t.Fatalf("the hand-made link is not under the bare temp folder (%s), so this test shows nothing", bare)
		}
		dir := TempDir(t)
		if followed(dir) != dir {
			t.Errorf("TempDir is %s and the code reads it as %s: a path printed with its links followed is not the one the test wrote", dir, followed(dir))
		}
		if !strings.HasPrefix(dir, target) {
			t.Errorf("TempDir is %s, want a folder under %s, the link's target", dir, target)
		}
	})
}
