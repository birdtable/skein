package index

import (
	"errors"
	"os"
)

// sysID is an error on Windows: a FileInfo there holds no volume or file
// index, which only the open file gives, through fileid (#3458, #3550).
func sysID(os.FileInfo) (dev, ino uint64, err error) {
	return 0, 0, errors.New("on Windows a file's volume and index are read from the open file, and there is none")
}
