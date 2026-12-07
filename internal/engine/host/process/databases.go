package process

import (
	"context"
	"io"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A FleetDatabase is a fleet's open database: its Store and the rows the
// door writes, each through its one writer, and its Close.
type FleetDatabase interface {
	spec.Store
	door.Rows
	io.Closer
}

// Databases opens the engine's databases: the machine's as the engine
// starts, before it listens, and a fleet's as the engine owns that fleet.
// The program hands one in, so the process names no store.
type Databases interface {
	Machine(ctx context.Context) (io.Closer, error)
	Fleet(ctx context.Context, name string) (FleetDatabase, error)
}
