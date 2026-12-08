package spec

import "time"

// The read of a fleet's event rows from skein-engine's socket: those of one
// kind over a span, in pages, since a client reads only so much of one
// answer.

// EngineEventsOfKindPath is the read's path.
const EngineEventsOfKindPath = "/events-of-kind"

// EngineEventsAsk asks for the event rows of Kind of the fleet Project, one
// the engine owns, from From to To, inclusive: those after After, from the
// start when it is nil.
type EngineEventsAsk struct {
	Contract int          `json:"contract"`
	Project  string       `json:"project"`
	Kind     string       `json:"kind"`
	From     time.Time    `json:"from"`
	To       time.Time    `json:"to"`
	After    *EventCursor `json:"after,omitempty"`
}

// An EventCursor is the last row of a page, in the read's order: its time,
// then its id.
type EventCursor struct {
	At time.Time `json:"at"`
	ID string    `json:"id"`
}

// EventPageBytes is the most the rows of one page hold as they are
// answered, unless its one row is larger: under what a client reads of an
// answer.
const EventPageBytes = 768 << 10

// EngineEventRows answers it: the rows as they have committed, oldest
// first, empty where there are none. A row whose data was too large for it
// carries DataBlob and no Data. More says rows follow the last of these.
type EngineEventRows struct {
	Contract int          `json:"contract"`
	Events   []SpoolEvent `json:"events"`
	More     bool         `json:"more,omitempty"`
}
