package root

// The runtime's capabilities, which the commands reach through spec.Wired
// by name and cmd/skein's wire_claude.go registers (#3177, #844).

import (
	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-204)
	if err := claude.Register(spec.Wired, ""); err != nil {
		panic(err)
	}
	spec.RegisterSessionFiles(claude.SessionFiles{})
}
