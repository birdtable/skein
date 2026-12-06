//go:build unix

package jobs

import "syscall"

// kill is the one signal Stop sends to an old slot's group, a seam for the
// tests.
var kill = syscall.Kill //nolint:gochecknoglobals // test seam: a test sends no real signal

// ownGroup is the caller's process group, which Stop never signals.
func ownGroup() int { return syscall.Getpgrp() }
