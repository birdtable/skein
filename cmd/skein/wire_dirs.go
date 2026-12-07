package main

import (
	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// readDirs is skein's folders, read from the process here at the entry
// (#3455): the one place outside internal/kernel/paths that reads HOME or an
// XDG variable for a folder. dirs.ReadHere reads the home from the
// environment as the system skein is built for keeps it, so the entry names
// no system. The commands are handed its Dirs as their callers move off
// paths.State and paths.Home, which #3455 then deletes. A command calls it
// once, through cmd.ReadDirs, and hands the Dirs down.
func readDirs() (paths.Dirs, error) {
	return dirs.ReadHere(getenv)
}

// sockets is the folder skein's sockets go in for skein's folders d, as
// skein-engine's own main finds it: the run folder, else this account's
// temp folder for skein.
func sockets(d paths.Dirs) (string, error) { return dirs.Sockets(d) }

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	cmd.ReadDirs = readDirs
}
