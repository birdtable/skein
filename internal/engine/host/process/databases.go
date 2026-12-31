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

// A MachineDatabase is the machine's open database: the count of the sends
// its agents make, what they and its jobs hold of the things it shares and
// the events no fleet holds, the engine's own runs and skein job's, and each
// database's upkeep settings, through its one writer, and its Close.
type MachineDatabase interface {
	spec.SendLog
	spec.MachineRoom
	spec.MachineSlots
	spec.MachineAccounts
	spec.MachineEvents
	spec.EngineRuns
	spec.JobHistory
	spec.ProjectRows
	spec.UpkeepSettingsRows
	io.Closer
}

// Databases opens the engine's databases: the machine's as the engine
// starts, before it listens, and a fleet's as the engine owns that fleet or
// its ledger is called for; Has is whether a fleet's was ever made, and
// makes nothing. The program hands one in, so the process names no store.
type Databases interface {
	Machine(ctx context.Context) (MachineDatabase, error)
	Fleet(ctx context.Context, name string) (FleetDatabase, error)
	Has(name string) (bool, error)
}
