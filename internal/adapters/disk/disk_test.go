package disk

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The walk's disk reads a folder's entries and a link's text as
// written, relative or not, and never follows it.
//
// What it costs when this fails: doctor reads a relative link into the hooks
// as its resolved path, or as nothing, and the copy it should name goes unsaid.
func TestDiskReadsEntriesAndALinksTextAsWritten(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "b"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "hooks"), filepath.Join(dir, "a")); err != nil {
		t.Fatal(err)
	}
	es, err := Disk{}.ReadDir(dir)
	if err != nil || len(es) != 2 || es[0].Name() != "a" || es[1].Name() != "b" {
		t.Fatalf("entries: %v, %v", es, err)
	}
	if got, err := (Disk{}).Readlink(filepath.Join(dir, "a")); err != nil || got != filepath.Join("..", "hooks") {
		t.Errorf("link: %q, %v", got, err)
	}
}

// A folder at 775 or 777 is one others can write, whatever the umask it was
// made under, and one at 755 is not; on Windows, which keeps no such bits, none
// is. One that is not there says so.
//
// What it costs when this fails: doctor passes a worktree every account of the
// group can write, or names every folder of a Windows PC.
func TestSharedWriteReadsTheGroupsAndOthersWrite(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	for mode, want := range map[os.FileMode]bool{0o755: false, 0o700: false, 0o775: true, 0o757: true} {
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
		if got, err := (Disk{}).SharedWrite(dir); err != nil || got != (want && filepath.Separator != '\\') {
			t.Errorf("%o: %v, %v", mode, got, err)
		}
	}
	if _, err := (Disk{}).SharedWrite(filepath.Join(dir, "none")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a folder that is not there: %v", err)
	}
}
