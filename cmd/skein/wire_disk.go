package main

// The disk doctor's worktree walk reads (11.5, #1831): a folder's entries
// and a link's text, read only.

import (
	"github.com/birdtable/skein/internal/adapters/disk"
	"github.com/birdtable/skein/internal/cli/cmd"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	cmd.Disk = disk.Disk{}
}
