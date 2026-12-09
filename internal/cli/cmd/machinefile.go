package cmd

import (
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// machineOf is machine.toml as a config tree read it, its Machine, the
// empty Config where it read none: the one place the commands take the
// machine file's own type from a tree.
func machineOf(m spec.MachineFile) machine.Config { return machine.Of(m) }
