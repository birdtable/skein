// Package disk reads a folder's entries and a link's text as written, for
// doctor's walk of each agent's worktree (11.5): the one place above
// it reads them from, wired by cmd/skein, so the walk opens no file itself.
// It only reads.
package disk

import (
	"io/fs"
	"os"
	"path/filepath"
)

// Disk is location.Disk on the machine's own filesystem.
type Disk struct{}

// ReadDir is dir's entries, sorted by name.
func (Disk) ReadDir(dir string) ([]fs.DirEntry, error) { return os.ReadDir(dir) }

// Readlink is the link at path's text as written, never followed.
func (Disk) Readlink(path string) (string, error) { return os.Readlink(path) }

// SharedWrite is whether the folder at dir, a link followed, is one its group
// or others can write by its mode. Windows keeps no such bits, so none is.
func (Disk) SharedWrite(dir string) (bool, error) {
	fi, err := os.Stat(dir)
	if err != nil {
		return false, err
	}
	return filepath.Separator != '\\' && fi.Mode().Perm()&0o022 != 0, nil
}
