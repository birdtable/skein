package main

import (
	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// readDirs is skein's folders, read from the process here at the entry:
// the one place outside internal/kernel/paths that reads HOME or an
// XDG variable for a folder. dirs.ReadHere reads the home from the
// environment as the system skein is built for keeps it, so the entry names
// no system. The commands are handed its Dirs as their callers move off
// paths.State and paths.Home, which then go. A command calls it
// once, through cmd.ReadDirs, and hands the Dirs down.
func readDirs() (paths.Dirs, error) {
	return dirs.ReadHere(getenv)
}

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	cmd.ReadDirs, cmd.ReadDirsIn = readDirs, dirs.ReadHere
	spec.RegisterSameFolder(dirs.SameFolder)
	bound.Wire()   // an agent's binding in those folders, as the view reads it
	machine.Wire() // and the config files in them, read only where no other account can write them
	bound.Use(bindingRows)
	config.Use(configRows)
}
