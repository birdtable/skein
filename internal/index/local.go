package index

import (
	"errors"
	"fmt"

	"github.com/birdtable/go-files/appdirs"
)

// The disk an index is on, as Disk says it.
const (
	diskLocal   = "local"
	diskUnknown = "unknown"
)

// local is the disk the state folder is on, as volume reads the one that
// holds it (go-files' Volume, a test's own in a test), and refuses one go-files reads as
// unsafe: WAL needs its -shm map on a local disk, and flock is unreliable on
// NFS and FUSE (D8 rule 15). A network share and FUSE are refused on every
// system, naming the type. A sync provider's folder is refused only where
// go-files names it SyncPlaceholder: a File Provider domain on macOS (iCloud
// Drive among them) and a Cloud Files sync root on Windows, both best effort
// until go-files#19 proves them. A sync client that keeps whole files in a
// plain folder leaves no mark, so go-files reads it Local and it opens:
// Dropbox and Syncthing on Linux, Syncthing everywhere. A file system go-files
// can't place is allowed, as the old Linux table allowed any file system it
// did not list, and is "unknown", never "local" (the hub's ruling of 3 Dec,
// #3441, until the Linux hosts' file systems are read). A system whose volumes
// go-files can't read at all (freebsd) is refused: nothing there read the
// disk.
func local(dir string, volume func(string) (appdirs.VolumeInfo, error)) (string, error) {
	v, err := volume(dir)
	if errors.Is(err, errors.ErrUnsupported) {
		return "", fmt.Errorf("%w: this system's volumes can't be read: %w", ErrNotLocal, err)
	}
	if err != nil {
		return "", err
	}
	switch v.Kind {
	case appdirs.Local:
		return diskLocal, nil
	case appdirs.Unknown:
		return diskUnknown, nil
	default:
		return "", fmt.Errorf("%w: it is on %s, which go-files reads as %s", ErrNotLocal, typeOf(v), v.Kind)
	}
}

// Disk is the disk the index's folder is on, as Open read it: "local", or
// "unknown" for a file system go-files can't place, which opens all the same.
func (x *Index) Disk() string { return x.disk }

// typeOf is the file system's name as the system gives it, or that it gave
// none.
func typeOf(v appdirs.VolumeInfo) string {
	if v.Type == "" {
		return "an unnamed file system"
	}
	return v.Type
}
