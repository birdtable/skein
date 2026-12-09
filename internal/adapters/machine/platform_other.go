package machine

// The one figure of this machine go-proc does not read yet: the kernel's
// version line, which wsl.go reads WSL from.

import (
	"errors"
	"io/fs"
	"os"
)

// kernelVersion is the running kernel's version line, for wsl.go. none is a
// machine with no /proc at all, so no Linux kernel (macOS, and Windows
// itself, outside WSL); a /proc whose version can't be read is an error,
// unread (R5).
func kernelVersion() (version []byte, none bool, err error) {
	if _, err := os.Stat("/proc"); errors.Is(err, fs.ErrNotExist) {
		return nil, true, nil
	}
	b, err := os.ReadFile("/proc/version")
	return b, false, err
}
