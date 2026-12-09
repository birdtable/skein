package root

// The config files skein runs on, the roster's layers and machine.toml,
// read only where no other account can write them, which the roster's
// reader and the config tree reach through spec.ConfigFiles and cmd/skein's
// wire_dirs.go registers.

import (
	rosterread "github.com/birdtable/skein/internal/facts/roster/read"
	"github.com/birdtable/skein/internal/machine"
)

func init() { //nolint:gochecknoinits // wires the reader as cmd/skein does (X-204)
	machine.Wire(rosterread.StarterKinds{})
}
