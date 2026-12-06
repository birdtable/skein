package accounts

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// fixture is the switcher's files the reader's own tests read, where the reader moved (#796):
// the selection's tests read a home's account from the same files.
const fixture = "../adapters/account/cswap/testdata/cswap"

// copyTree copies the fixture into a folder of the test's own, so a test can
// break a file without touching the one in the tree.
func copyTree(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(fixture, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(fixture, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o700)
		}
		b, err := os.ReadFile(p) //nolint:gosec // the test's own fixture
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}
