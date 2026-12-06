//go:build !windows

package machine

import (
	"errors"
	"io/fs"
	"os"

	"github.com/birdtable/go-proc/load"
	"github.com/birdtable/go-proc/memory"
)

// platformMemory is go-proc's reading of this machine's memory (A-31).
func platformMemory() (memory.Reading, error) { return memory.Read() }

// onlineCores is go-proc's count of this machine's cores online.
func onlineCores() (int, error) { return load.Online() }

// kernelVersion is the running kernel's version line, for wsl.go. none is a
// machine with no /proc at all, so no Linux kernel (macOS); a /proc whose
// version can't be read is an error, unread (R5).
func kernelVersion() (version []byte, none bool, err error) {
	if _, err := os.Stat("/proc"); errors.Is(err, fs.ErrNotExist) {
		return nil, true, nil
	}
	b, err := os.ReadFile("/proc/version")
	return b, false, err
}
