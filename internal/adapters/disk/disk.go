// Package disk reads a folder's entries and a link's text as written, for
// doctor's walk of each agent's worktree (11.5, #1831): the one place above
// it reads them from, wired by cmd/skein, so the walk opens no file itself.
// It only reads.
package disk

import (
	"io/fs"
	"os"
)

// Disk is location.Disk on the machine's own filesystem.
type Disk struct{}

// ReadDir is dir's entries, sorted by name.
func (Disk) ReadDir(dir string) ([]fs.DirEntry, error) { return os.ReadDir(dir) }

// Readlink is the link at path's text as written, never followed.
func (Disk) Readlink(path string) (string, error) { return os.Readlink(path) }
