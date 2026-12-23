package cmd

import "github.com/birdtable/skein/internal/domain/roster"

// machineOf is machine.toml as a config tree read it, its Machine, the
// empty Machine where it read none: the one place the commands take the
// machine file's own type from a tree.
func machineOf(m *roster.Machine) roster.Machine { return roster.MachineOf(m) }
