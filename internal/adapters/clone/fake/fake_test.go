package fake_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/adapters/clone/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The fake clone is a copy of the folder, its subfolders and links, that
// refuses a dst already there and, with No, is spec.ErrNoClone, as the
// port says a clone behaves.
//
// What it costs when this fails: the setup step's tests pass on a clone
// that keeps half a folder or writes over one.
func TestTheFakeCloneCopiesAFolderAndRefusesOneThere(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(filepath.Join(src, "a", "b"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a", "b", "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a/b/f", filepath.Join(src, "l")); err != nil {
		t.Fatal(err)
	}
	c := &fake.Cloner{}
	dst := filepath.Join(dir, "dst")
	if err := c.Clone(t.Context(), src, dst); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "l")); err != nil || string(b) != "x" {
		t.Errorf("the clone's link reads %q, %v", b, err)
	}
	if err := c.Clone(t.Context(), src, dst); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a clone over a folder there: %v", err)
	}
	no := &fake.Cloner{No: true}
	if err := no.Clone(t.Context(), src, filepath.Join(dir, "none")); !errors.Is(err, spec.ErrNoClone) || len(no.Calls) != 1 {
		t.Errorf("No: %v, calls %v", err, no.Calls)
	}
}
