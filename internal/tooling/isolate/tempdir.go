package isolate

import (
	"path/filepath"
	"testing"
)

// TempDir is t.TempDir with its links followed: the folder as the system
// spells it once every link on the way is resolved, /private/tmp/... where a
// Mac's TMPDIR sits under /tmp. A test that builds its paths from it gives
// the code nothing to resolve, so a path the code prints as given and one it
// prints with its links followed are the same string, whatever TMPDIR is
// (Refs #896: three drain proofs went red on a path printed one
// way and expected the other). The branch push holds a test file to it:
// gate tempdirs counts the bare temp folder calls against gate/tempdirs.txt.
// A test that means to run under a link, as a folder guard's does, keeps its
// bare call and its row.
func TempDir(t testing.TB) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}
