package gitread

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/runcost"
)

// A checkout's stamp stands through a reading of it, whose git status leaves
// the index as it was, and moves once a file is staged, a commit is made or
// its branch on origin moves. Another branch's fetch does not move it, and
// taking it starts no program. A folder whose HEAD or index can't be read has
// none that stands (B-752).
//
// What it costs when this fails: work in a down agent's folder is taken for
// clean for half an hour, or each fetch has every down folder read again.
func TestAStampStandsWhileACleanCheckoutDoes(t *testing.T) { //nolint:paralleltest // serial: it counts the programs the process starts, which a test beside it adds to
	clone, move := refClone(t)
	was := runcost.Read(nil)
	stamp := StampOf(clone)
	if n := len(runcost.Read(nil).Since(was).Starts); n != 0 {
		t.Errorf("a stamp started %d programs", n)
	}
	stands := func(when string, want bool) {
		t.Helper()
		if path, moved := stamp.Moved(); moved == want {
			t.Errorf("%s: moved %v at %q, want it to stand: %v", when, moved, path, want)
		}
	}
	stands("at once", true)
	touched := time.Now().Add(-30 * time.Minute)
	// a file touched and not changed, which a git status that may write
	// would refresh the index for
	must(t, os.Chtimes(filepath.Join(clone, "skein.toml"), touched, touched))
	if _, err := Read(t.Context(), clone); err != nil {
		t.Fatal(err)
	}
	stands("after a reading", true)
	gitIn(t, clone, "update-ref", "refs/remotes/origin/other", "HEAD")
	stands("another branch fetched", true)

	for _, c := range []struct {
		what string
		do   func()
	}{
		{"its branch on origin moved", move},
		{"a file staged", func() {
			must(t, os.WriteFile(filepath.Join(clone, "skein.toml"), []byte("cap = 2\n"), 0o600))
			gitIn(t, clone, "add", "skein.toml")
		}},
		{"a commit", func() { gitIn(t, clone, "commit", "-q", "--allow-empty", "-m", "c") }},
		{"HEAD detached", func() { gitIn(t, clone, "checkout", "-q", "--detach") }},
	} {
		agedBack(t, clone)
		stamp = StampOf(clone)
		stands("before "+c.what, true)
		c.do()
		stands(c.what, false)
	}

	agedBack(t, clone)
	must(t, os.Remove(filepath.Join(clone, ".git", "index")))
	stamp = StampOf(clone)
	stands("no index", false)
	stamp = StampOf(filepath.Join(clone, "hooks"))
	stands("not a checkout's top", false)
}
