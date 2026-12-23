package machine

import (
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ConfigPath is d.MachineFile, forwarded until its last caller asks d.
func ConfigPath(d paths.Dirs) (string, error) { return d.MachineFile() }

// ErrNoConfig is a machine with no machine.toml: read, and none written
// (spec.ErrNoMachineFile, the one error).
var ErrNoConfig = spec.ErrNoMachineFile
