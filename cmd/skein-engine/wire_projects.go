package main

// The machine's registry of projects, as the Engine's own code reads it: through
// its door, as the holds are, which is where the machine's database keeps it.

import (
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	spec.RegisterProjectRows(func(state string) spec.ProjectRows { return engineclient.AtSocket(state) })
}
