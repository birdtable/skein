package starterfile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A folder's files are read whole by name, only those that end as asked, a
// folder that is not there holds none, and one too large to be a person's own is
// refused by its path and not left out.
//
// What it costs when this fails: a copied fleet lacks a kind and nobody is told.
func TestFilesAreReadWholeOrRefused(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	if got, err := Files(filepath.Join(dir, "none"), 10, ".md"); err != nil || len(got) != 0 {
		t.Errorf("a folder that is not there holds %v, %v", got, err)
	}
	for name, body := range map[string]string{"a.md": "one", "b.toml": "two", "c.txt": "three"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := Files(dir, 10, ".md", ".toml"); err != nil || len(got) != 2 || string(got["a.md"]) != "one" || string(got["b.toml"]) != "two" {
		t.Errorf("it holds %q, %v", got, err)
	}
	if got, err := Files(dir, 2, ".md"); err == nil || got != nil {
		t.Errorf("a file past the limit is %q, %v", got, err)
	}
}
