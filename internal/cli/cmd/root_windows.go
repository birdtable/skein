package cmd

import (
	"os"

	"golang.org/x/sys/windows"
)

// euid is 0 for an elevated token, Windows' root, and the system's -1
// otherwise (#3458).
func euid() int { return asRoot(windows.GetCurrentProcessToken().IsElevated(), os.Geteuid()) }

// asRoot is the uid R6 reads for a run whose token is elevated or not: 0
// when it is, so an elevated console is refused as root is, and uid as the
// system gave it otherwise.
func asRoot(elevated bool, uid int) int {
	if elevated {
		return 0
	}
	return uid
}
