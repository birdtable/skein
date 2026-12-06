package disk

import (
	"os"
	"path/filepath"
	"testing"
)

// #1831. The walk's disk reads a folder's entries and a link's text as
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
