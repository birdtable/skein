//go:build unix

package index

import (
	"errors"
	"os"
	"syscall"
)

// sysID is the file's device and inode from its info alone, for Stat,
// which has no open file; Identify reads them through fileid. It moved
// here from kernel/fact, which holds to the standard library (#3550).
func sysID(fi os.FileInfo) (dev, ino uint64, err error) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, errors.New("no device and inode on this system")
	}
	return uint64(st.Dev), st.Ino, nil //nolint:gosec,unconvert,nolintlint // never negative; Dev's type differs by system, so each fires on one
}
