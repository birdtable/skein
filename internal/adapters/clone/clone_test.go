package clone_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/adapters/clone"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The build's cloner clones nothing, and says so as spec.ErrNoClone with
// nothing written, so a worktree runs its setup step itself.
//
// What it costs when this fails: a worktree is told its install was
// cloned, and starts with no install at all.
func TestTheBuildsClonerClonesNothingAndSaysSo(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	if err := os.Mkdir(src, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := (clone.None{}).Clone(t.Context(), src, dst); !errors.Is(err, spec.ErrNoClone) {
		t.Errorf("None.Clone: %v, want ErrNoClone", err)
	}
	if _, err := os.Lstat(dst); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("None.Clone wrote %s: %v", dst, err)
	}
}
