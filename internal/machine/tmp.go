package machine

// A run's own TMPDIR on this machine: made for the run, and
// removed whole once it ends, read-only folders and all.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// MakeTemp makes parent, and a new folder in it named prefix and a random
// tail, each for this user only.
func MakeTemp(parent, prefix string) (string, error) {
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(parent, prefix)
}

// MakeTempUnder is MakeTemp under root where root is a folder, and under
// the TMPDIR this process was given where it is not.
func MakeTempUnder(root, prefix string) (string, error) {
	if fi, err := os.Stat(root); err == nil && fi.IsDir() {
		return os.MkdirTemp(root, prefix)
	}
	return MakeTemp(os.TempDir(), prefix)
}

// RemoveTemp is os.RemoveAll of dir, and again once every folder under it
// may be written: a run can leave a folder it made read-only, as Go's
// module downloads are, which RemoveAll alone cannot empty.
func RemoveTemp(dir string) error {
	if os.RemoveAll(dir) == nil {
		return nil
	}
	// Every folder that can be made writable is: one that can't stops no
	// other, and is named with the second RemoveAll's error if it stays.
	var stuck []error
	walked := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			if err := os.Chmod(p, 0o700); err != nil { //nolint:gosec // the run's own folder, owned by this user, about to go
				stuck = append(stuck, err)
			}
		}
		return nil
	})
	if err := os.RemoveAll(dir); err != nil {
		return errors.Join(append([]error{err, walked}, stuck...)...)
	}
	return nil
}
