package spec

import (
	"context"
	"time"
)

// What a start the Host holds waits for.
const (
	WaitsForPlace  = "place"
	WaitsForMemory = "memory"
	WaitsForLogin  = "login"
)

// A HostQueued is one host_queue row: a start of Agent of Project that the
// Host of Machine accepted at Since and holds until what it WaitsFor is
// free, with the Reason a person reads.
type HostQueued struct {
	Project  string
	Machine  string
	Agent    string
	WaitsFor string
	Reason   string
	Since    time.Time
}

// HostQueue are a fleet's host_queue rows, as its one writer keeps them.
type HostQueue interface { //nolint:iface // port: the store implements it and the Host calls it, outside this package
	// HoldStart writes q over the row of its project, machine and agent. A
	// start held already keeps its Since, and so its turn.
	HoldStart(ctx context.Context, q HostQueued) error
	// HeldStarts are project's rows on machine, the oldest first.
	HeldStarts(ctx context.Context, project, machine string) ([]HostQueued, error)
	// DropStart removes the one row, and is nil where there is none.
	DropStart(ctx context.Context, project, machine, agent string) error
}
