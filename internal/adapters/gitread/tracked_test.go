package gitread

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Tracked answers for a committed file, a staged one and a folder holding
// either, and not for an ignored or an untracked file; a name with a
// pattern's characters is read as a name, so "*.log" asks after a file
// called that and not every log.
//
// What it costs when this fails: skein clear removes a file git tracks, a
// change the agent meant to commit, or refuses the build output it was
// asked to clear.
func TestTrackedIsGitsIndexAndNeverAnIgnoredFileOrAPattern(t *testing.T) {
	t.Parallel()
	if noGit(t) {
		return
	}
	repo := isolate.TempDir(t)
	gitIn(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("out/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeIn(t, repo, "src/main.go")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "a file")
	writeIn(t, repo, "staged/new.go")
	gitIn(t, repo, "add", "staged/new.go")
	writeIn(t, repo, "untracked.txt")
	writeIn(t, repo, "a.log")
	writeIn(t, repo, "out/bin")

	ctx := context.Background()
	for rel, want := range map[string]bool{
		"src/main.go": true, "src": true, "staged/new.go": true, "staged": true,
		".gitignore": true, "untracked.txt": false, "out": false, "out/bin": false, "*.log": false, "*.go": false,
	} {
		got, err := Tracked(ctx, repo, rel)
		if err != nil {
			t.Fatalf("Tracked(%q): %v", rel, err)
		}
		if got != want {
			t.Errorf("Tracked(%q) = %v, want %v", rel, got, want)
		}
	}
}
