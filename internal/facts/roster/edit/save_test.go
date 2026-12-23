package edit

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Save puts the new bytes over the old ones, keeps the file's mode and leaves
// nothing beside it.
//
// What it costs when this fails: a roster only its owner could read is open
// to the machine after skein agent add, or a temp file is read as a kind.
func TestSaveReplacesAFileAndKeepsItsMode(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	path := filepath.Join(dir, "skein.toml")
	if err := os.WriteFile(path, []byte("cap = 1\ncap_note = \"the longer one\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(path, []byte("cap = 2\n")); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if after.Mode() != before.Mode() {
		t.Errorf("the mode went from %v to %v", before.Mode(), after.Mode())
	}
	if got := textAt(t, path); got != "cap = 2\n" {
		t.Errorf("the file holds %q", got)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 1 {
		t.Errorf("beside the file: %v, %v", left, err)
	}
}

// Create makes a file, and refuses one that is there, which keeps every byte.
//
// What it costs when this fails: skein agent add writes a template over the
// kind or the agent's settings a person wrote.
func TestCreateNeverWritesOverAFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(isolate.TempDir(t), "builder.toml")
	if err := Create(path, []byte("model = \"opus\"\n")); err != nil {
		t.Fatal(err)
	}
	if err := Create(path, []byte("model = \"haiku\"\n")); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a second Create: %v, want that the file exists", err)
	}
	if got := textAt(t, path); got != "model = \"opus\"\n" {
		t.Errorf("the file holds %q", got)
	}
}

// textAt is what the file at path holds.
func textAt(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
