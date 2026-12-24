package folder

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A folder's entries are read; a folder that is missing, the ones above it
// too, is not there; and one that is a file, or lies below one, is unread,
// whose error is not that nothing is there.
//
// What it costs when this fails: on Windows what could not be read is taken
// for nothing (R5).
func TestAFileWhereAFolderGoesIsNotAMissingOne(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Entries(dir); err != nil || len(got) != 1 || got[0].Name() != "file" {
		t.Errorf("a folder: %v %v", got, err)
	}
	for _, at := range []string{file, filepath.Join(file, "below"), filepath.Join(file, "far", "below")} {
		if got, err := Entries(at); err == nil || errors.Is(err, fs.ErrNotExist) || got != nil {
			t.Errorf("%s: %v %v, want it unread", at, got, err)
		}
	}
	for _, at := range []string{filepath.Join(dir, "missing"), filepath.Join(dir, "missing", "below")} {
		if got, err := Entries(at); !errors.Is(err, fs.ErrNotExist) || got != nil {
			t.Errorf("%s: %v %v, want it missing", at, got, err)
		}
	}
}
