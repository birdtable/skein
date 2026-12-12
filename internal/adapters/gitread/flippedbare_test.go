package gitread

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// TestAFlippedBareCloneIsNamedInThePhaseRead holds that a clone with a work
// tree and core.bare=true, which a hook's git init under the push's GIT_DIR
// writes, is named by the read that fails on it, with its repair.
//
// What it costs when this fails: git's "not the top of its git repository"
// blocks every lane's push and nothing says which clone flipped.
func TestAFlippedBareCloneIsNamedInThePhaseRead(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	clone := filepath.Join(root, "clone")
	gitIn(t, root, "init", "-q", "-b", "main", clone)
	gitIn(t, clone, "commit", "-q", "--allow-empty", "-m", "a")
	gitIn(t, clone, "config", "core.bare", "true")
	_, err := Show(context.Background(), clone, "HEAD", "phase.json")
	if err == nil || !strings.Contains(err.Error(), "has core.bare=true but a work tree") || !strings.Contains(err.Error(), "config core.bare false") {
		t.Fatalf("a flipped clone's read must name the cause and the repair: %v", err)
	}
	gitIn(t, clone, "config", "core.bare", "false")
	_, err = Show(context.Background(), clone, "HEAD", "phase.json")
	if err == nil || strings.Contains(err.Error(), "core.bare") {
		t.Errorf("a repaired clone's missing file must not blame core.bare: %v", err)
	}
}
