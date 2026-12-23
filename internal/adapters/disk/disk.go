// Package disk reads a folder's entries and a link's text as written, for
// doctor's walk of each agent's worktree (11.5): the one place above
// it reads them from, wired by cmd/skein, so the walk opens no file itself.
// It only reads.
package disk

import (
	"io/fs"
	"os"

	"github.com/birdtable/go-files/trust"
)

// Disk is location.Disk on the machine's own filesystem.
type Disk struct{}

// ReadDir is dir's entries, sorted by name.
func (Disk) ReadDir(dir string) ([]fs.DirEntry, error) { return os.ReadDir(dir) }

// Readlink is the link at path's text as written, never followed.
func (Disk) Readlink(path string) (string, error) { return os.Readlink(path) }

// SharedWrite is whether an account besides the owner and root can write the
// folder at dir, a link followed, as go-files' trust judges it: the mode bits,
// and the access list on macOS and Windows. byMode is whether the mode lets
// its group or others, and byList says each account or group a list lets.
func (Disk) SharedWrite(dir string) (byMode bool, byList []string, err error) {
	f, err := os.Open(dir) //nolint:gosec // a folder the roster or skein's state names, opened to be judged
	if err != nil {
		return false, nil, err
	}
	defer f.Close() //nolint:errcheck // opened to be judged, nothing written
	return shared(trust.OthersWrite(f))
}

// shared reads trust.OthersWrite's answer: one finding or more is yes, none
// with no error is no, and an error with none is unread, never no. A finding
// whose mend takes mode bits away is the mode's, and any other a list's.
func shared(found []*trust.Unsafe, err error) (byMode bool, byList []string, _ error) {
	for _, u := range found {
		if u.Fix.Clear != 0 {
			byMode = true
		} else {
			byList = append(byList, u.Observed)
		}
	}
	if len(found) > 0 {
		err = nil // a yes stands where the rest is unread
	}
	return byMode, byList, err
}
