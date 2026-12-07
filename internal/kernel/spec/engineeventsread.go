package spec

import "time"

// The read of a fleet's event rows from skein-engine's socket: those of one
// kind over a span.

// EngineEventsOfKindPath is the read's path.
const EngineEventsOfKindPath = "/events-of-kind"

// EngineEventsAsk asks for the event rows of Kind of the fleet Project, one
// the engine owns, from From to To, inclusive.
type EngineEventsAsk struct {
	Contract int       `json:"contract"`
	Project  string    `json:"project"`
	Kind     string    `json:"kind"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
}

// EngineEventRows answers it: the rows as they have committed, oldest
// first, empty where there are none. A row whose data was too large for it
// carries DataBlob and no Data.
type EngineEventRows struct {
	Contract int          `json:"contract"`
	Events   []SpoolEvent `json:"events"`
}
