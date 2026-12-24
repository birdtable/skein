// Package folder reads a folder's entries and tells one that is not there from
// one that could not be read, on every system.
package folder

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/birdtable/go-files/confine"
)

// Entries is what dir holds. A dir that is missing is fs.ErrNotExist. One that
// is a file, or lies below one, is an error that is not: Windows answers "not
// there" for it too, so the folders above are asked.
func Entries(dir string) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if !errors.Is(err, fs.ErrNotExist) {
		return entries, err
	}
	// Nearest stops at a file on its way up; what it looks for is no matter
	if _, up := confine.Nearest(dir, filepath.Base(dir), ""); up != nil && !errors.Is(up, fs.ErrNotExist) {
		return nil, up
	}
	return nil, err
}
