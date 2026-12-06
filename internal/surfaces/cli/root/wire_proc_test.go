package root

// The process table, which the launch check reaches through
// spec.WiredProcesses and cmd/skein's wire_proc.go registers (#3595).

import (
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-204)
	spec.RegisterProcesses(proc.Reader{})
}
