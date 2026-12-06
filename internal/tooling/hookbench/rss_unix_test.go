//go:build unix

package main

import (
	"syscall"
	"testing"
)

func TestRSSUnitsFollowTheOS(t *testing.T) {
	ru := &syscall.Rusage{Maxrss: 4096 * 1024}
	if got := maxRSSKiB(ru, "darwin"); got != 4096 {
		t.Errorf("darwin = %d, want 4096", got)
	}
	if got := maxRSSKiB(ru, "linux"); got != 4096*1024 {
		t.Errorf("linux = %d, want %d", got, 4096*1024)
	}
}
