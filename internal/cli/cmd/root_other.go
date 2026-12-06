//go:build !windows

package cmd

import "os"

// euid is the effective user id.
func euid() int { return os.Geteuid() }
