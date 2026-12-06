package machine

// The disk guard's reading (#3475): the free space of the volume a folder
// is on, through go-files' appdirs.Free, never a program (R8).

import (
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stateDisk is the free space of the volume skein's state folder state is
// on, unread when no folder is named.
func stateDisk(state string) spec.DiskReading {
	if state == "" {
		return spec.DiskReading{Unread: "skein's state folder is not known"}
	}
	return Disk(state)
}

// Disk is the free space of the volume dir is on, read at dir or, where it
// is not made yet, at its nearest parent that is: a first start makes its
// folders on the volume of the folder above them. What the OS did not say
// is Unread, never free (R5).
func Disk(dir string) spec.DiskReading {
	r := spec.DiskReading{Path: dir}
	at, err := existing(dir)
	if err != nil {
		r.Unread = err.Error()
		return r
	}
	r.Path = at
	n, err := free(at)
	if err != nil {
		r.Unread = at + ": " + err.Error()
		return r
	}
	r.Free = &n
	return r
}

// existing is dir, or its nearest parent that is there.
func existing(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("no folder to read the free space of")
	}
	p := filepath.Clean(dir)
	for {
		_, err := os.Stat(p)
		if err == nil {
			return p, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		up := filepath.Dir(p)
		if up == p {
			return "", err
		}
		p = up
	}
}

// free is what an unprivileged process may still write on the volume path is
// on, the share kept for root left out. The error is the system's own, since
// Disk names the path already.
func free(path string) (int64, error) {
	n, err := appdirs.Free(path)
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		return 0, pe.Err
	}
	if err != nil {
		return 0, err
	}
	return int64(min(n, math.MaxInt64)), nil
}
