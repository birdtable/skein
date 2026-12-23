package doctor

import (
	"errors"
	"io/fs"
	"slices"
	"strings"

	"github.com/birdtable/go-shell/shell"
)

// Modes reads whether a folder's group or others can write it.
type Modes interface {
	SharedWrite(dir string) (bool, error)
}

// Named is a folder and what doctor calls it.
type Named struct{ Name, Path string }

// SharedFolders are doctor's lines on folders another account may write: one
// warning that names each of them, with the one command that mends them all,
// and an unread line for each whose mode could not be read. A folder that is
// not there yet is neither, and one given twice is said once.
func SharedFolders(disk Modes, folders []Named) (warnings, unread []string) {
	var said, open, seen []string
	for _, f := range folders {
		if f.Path == "" || slices.Contains(seen, f.Path) {
			continue
		}
		seen = append(seen, f.Path)
		shared, err := disk.SharedWrite(f.Path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			unread = append(unread, "who can write "+f.Name+": "+err.Error())
		case shared:
			said = append(said, f.Name+" "+f.Path)
			open = append(open, f.Path)
		}
	}
	if len(said) == 0 {
		return nil, unread
	}
	line := "writable by their group or by others: " + strings.Join(said, ", ")
	if fix, err := shell.Quote(shell.POSIX, append([]string{"chmod", "-R", "go-w"}, open...)); err == nil {
		line += "; to mend it, run " + fix
	}
	return []string{line}, unread
}
