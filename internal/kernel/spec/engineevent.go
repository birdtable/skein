package spec

import "context"

// EngineEventPath is the path of the write of one event of an owned fleet.
const EngineEventPath = "/event"

// EngineEvent puts one event into the fleet of its project. Payload is the
// data too large for the event's row, which Event.DataBlob names, and nil
// where the event names none.
type EngineEvent struct {
	Contract int        `json:"contract"`
	Event    SpoolEvent `json:"event"`
	Payload  []byte     `json:"payload,omitempty"`
}

// An EventPut is one event of several written together, and the payload it
// brings, as PutEvent takes them.
type EventPut struct {
	Event   SpoolEvent
	Payload []byte
}

// EngineEvents is the write of a fleet's events to skein-engine's socket.
// PutEvent returns once the engine's one writer has committed e, which it
// finds by its id, so an event sent again changes nothing. A socket that
// does not answer is ErrEngineDown, a fleet it does not own
// ErrEngineNotOwned, and an event the record refuses ErrRefusedRow.
type EngineEvents interface {
	PutEvent(ctx context.Context, e SpoolEvent, payload []byte) error
}
