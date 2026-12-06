package dirs

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/birdtable/go-files/confine"
)

// MkdirGroup makes the folder dir for this account and the group named group
// to reach, with perm, 0750 or 0710, through go-files' confine.MkdirGroup,
// which sets the group on the made folder's own handle. A folder already
// there is taken only as this call would have made it, and is never changed.
// A group this account isn't in is refused, matching fs.ErrPermission, and
// on macOS that is also any group past the 16 the system answers: it fails
// closed. dir's parent must exist, and
// whether the group may search it and the folders above is their owner's
// layout: none of them is changed.
func MkdirGroup(dir, group string, perm fs.FileMode) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("the folder %q for the group %q is not an absolute path", dir, group)
	}
	parent, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return fmt.Errorf("the folder %s for the group %q can't be made: %w", dir, group, err)
	}
	defer func() { _ = parent.Close() }() //nolint:errcheck // a folder opened to make one beneath: nothing was written through it
	made, err := confine.MkdirGroup(parent, filepath.Base(dir), group, perm)
	if err != nil {
		return fmt.Errorf("the folder %s for the group %q was refused: %w", dir, group, err)
	}
	return made.Close()
}
