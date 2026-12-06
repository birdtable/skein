//go:build unix

package main

import (
	"os"
	"syscall"
)

// peakKiB is a finished child's peak resident memory in KiB, from its
// rusage, and whether the system reported one.
func peakKiB(ps *os.ProcessState, goos string) (int64, bool) {
	ru, ok := ps.SysUsage().(*syscall.Rusage)
	if !ok {
		return 0, false
	}
	return maxRSSKiB(ru, goos), true
}

// maxRSSKiB turns a child's rusage into KiB: Linux reports KiB, Darwin bytes.
func maxRSSKiB(ru *syscall.Rusage, goos string) int64 {
	if goos == "darwin" {
		return ru.Maxrss / 1024
	}
	return ru.Maxrss
}
