// Package starterfile is where a new project's first files are read and
// written: whether a skein.toml is there, the folder it would go in, and a
// file made only where none is. The plan in app/initfleet calls it, so the
// plan itself touches no file, and a roster file is written through
// facts/roster/edit.
package starterfile

import (
	"errors"
	"io/fs"
	"os"
)

// Cwd is the folder the process is in.
func Cwd() (string, error) { return os.Getwd() }

// Exists is whether path is there; an error is a path that could not be read
// either way.
func Exists(path string) (bool, error) {
	_, err := os.Stat(path)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	}
	return false, err
}

// IsDir is whether path, which is there, is a folder.
func IsDir(path string) (bool, error) {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir(), err
}

// MakeDir makes dir and what is above it.
func MakeDir(dir string) error { return os.MkdirAll(dir, 0o750) }

// WriteNew writes a file that must not be there yet.
func WriteNew(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // a project file, read by people
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Close())
}
