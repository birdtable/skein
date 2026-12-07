package spec

import "context"

// EngineMachineEventsPath is the path of the write of the machine's events.
const EngineMachineEventsPath = "/machine-events"

// EngineMachineEvents puts events of no fleet into the machine's database,
// each as /event takes one, several to a request.
type EngineMachineEvents struct {
	Contract int          `json:"contract"`
	Events   []SpoolEvent `json:"events"`
}

// MachineEvents is the write of the machine's events. PutMachineEvents
// commits all of them or none, each found by its id, so an event sent again
// changes nothing. An event that names a fleet, or that the record refuses,
// is ErrRefusedRow, and a socket that does not answer ErrEngineDown.
type MachineEvents interface { //nolint:iface // port: the store and the engine's client implement it, outside this package
	PutMachineEvents(ctx context.Context, events []SpoolEvent) error
}
