// Package starterfile is where a new project's first files are read and
// written: whether a skein.toml is there, the folder it would go in, and a
// file made only where none is. The plan in app/initfleet calls it, so the
// plan itself touches no file, and a roster file is written through
// facts/roster/edit.
package starterfile

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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

// Files are the plain files in dir whose names end in one of ends, each by its
// name with what it holds, none where dir is not there. A link, a folder and a
// file past maxFile are left to the caller as an error naming it.
func Files(dir string, maxFile int64, ends ...string) (map[string][]byte, error) {
	es, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, e := range es {
		if !slices.Contains(ends, filepath.Ext(e.Name())) {
			continue
		}
		at := filepath.Join(dir, e.Name())
		if fi, err := e.Info(); err != nil {
			return nil, err
		} else if !fi.Mode().IsRegular() || fi.Size() > maxFile {
			return nil, fmt.Errorf("%s is not a plain file of at most %d KB", at, maxFile>>10)
		}
		if out[e.Name()], err = os.ReadFile(at); err != nil { //nolint:gosec // a kind's file beside the roster a person picked
			return nil, err
		}
	}
	return out, nil
}

// Holds is whether the file at path holds body and no more: one that is gone, or
// can't be read, does not.
func Holds(path string, body []byte) bool {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() != int64(len(body)) {
		return false
	}
	b, err := os.ReadFile(path) //nolint:gosec // a file setup wrote, in the folder a person picked
	return err == nil && bytes.Equal(b, body)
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
