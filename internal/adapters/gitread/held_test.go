package gitread

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A repository with commits and no remote is read with git once, and then not
// until it moves; once a remote holds its commits it reads as clean, and that
// answer is never kept.
//
// What it costs when this fails: every prune starts about seven git processes
// for each of an agent's old test repositories, 12 minutes for 1,500; or a
// kept answer stands for one that has moved.
func TestARepositoryWithNoRemoteIsReadOnceUntilItMoves(t *testing.T) { //nolint:paralleltest // serial: it counts the process's git starts
	repo := isolate.TempDir(t)
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "config", "maintenance.auto", "false")
	must(t, os.WriteFile(filepath.Join(repo, "a"), []byte("a\n"), 0o600))
	gitIn(t, repo, "add", "a")
	gitIn(t, repo, "commit", "-q", "-m", "a")
	agedBack(t, repo)
	keptOnDisk(t)
	read := func() (unpushed int, started bool) {
		t.Helper()
		was := runcost.Read(nil)
		st, err := DefaultBranch{}.HeldStatus(context.Background(), repo)
		if err != nil || st.Unpushed == nil {
			t.Fatalf("%+v, %v", st, err)
		}
		return *st.Unpushed, runcost.Read(nil).Since(was).Children > 0
	}
	if n, started := read(); n != 1 || !started {
		t.Fatalf("the first read: %d unpushed, git started %t", n, started)
	}
	if n, started := read(); n != 1 || started {
		t.Errorf("a repository that did not move: %d unpushed, git started %t, want 1 and no git", n, started)
	}
	newProcess() // each skein prune is a process of its own
	if n, started := read(); n != 1 || started {
		t.Errorf("the next process: %d unpushed, git started %t, want 1 and no git", n, started)
	}
	// a remote's branch, under a folder of its own, takes the commit
	gitIn(t, repo, "update-ref", "refs/remotes/backup/topic/main", "HEAD")
	for range 2 {
		if n, started := read(); n != 0 || !started {
			t.Errorf("once a remote holds the commit: %d unpushed, git started %t, want 0, read each time", n, started)
		}
	}
}
