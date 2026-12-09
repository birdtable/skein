package view

import (
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/view/read"
)

// ReaderConfig is the view's reader over this machine, under d: the
// reader's defaults, with machine.toml's readers, the machine file's,
// handed in.
func ReaderConfig(d paths.Dirs) (read.Config, error) {
	return read.Default(d, read.MachineFiles{Path: machine.ConfigPath, Read: machine.ReadView})
}
