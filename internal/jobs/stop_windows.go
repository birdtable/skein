//go:build windows

package jobs

import (
	"errors"
	"syscall"
)

// errNoGroups is a stop of a slot that records a process group and no tree:
// an older skein's record. Windows has no process groups, so only a tree
// is ended there (#3458).
var errNoGroups = errors.New("this system has no process groups: only a run's tree can be ended")

// kill is the one signal Stop sends to an old slot's group, a seam for the
// tests. On Windows it refuses, naming why.
var kill = func(int, syscall.Signal) error { return errNoGroups }

// ownGroup is the caller's process group: none on Windows, which no
// recorded group (always above 1) equals.
func ownGroup() int { return -1 }
