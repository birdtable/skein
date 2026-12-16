package spec

import (
	"context"
	"time"
)

// The read of a fleet's event rows from skein-engine's socket: those of one
// kind over a span, in pages, since a client reads only so much of one
// answer.

// EngineEventsOfKindPath is the read's path.
const EngineEventsOfKindPath = "/events-of-kind"

// EngineEventsAsk asks for the event rows of Kind of the fleet Project, one
// the engine owns, from From to To, inclusive: those after After, from the
// start when it is nil. Held asks, with After, how many rows of Kind the
// fleet holds from From to After, After's own row among them: a reader that
// keeps what it read before asks only for the rows past its last one, and
// counts its own against this to know none landed behind it.
type EngineEventsAsk struct {
	Contract int          `json:"contract"`
	Project  string       `json:"project"`
	Kind     string       `json:"kind"`
	From     time.Time    `json:"from"`
	To       time.Time    `json:"to"`
	After    *EventCursor `json:"after,omitempty"`
	Held     bool         `json:"held,omitempty"`
}

// An EventCursor is the last row of a page, in the read's order: its time,
// then its id.
type EventCursor struct {
	At time.Time `json:"at"`
	ID string    `json:"id"`
}

// EventPageBytes is the most the rows of one page of events hold: the
// door's DoorPageBytes.
const EventPageBytes = DoorPageBytes

// EngineEventRows answers it: the rows as they have committed, oldest
// first, empty where there are none. A row whose data was too large for it
// carries DataBlob and no Data. More says rows follow the last of these.
// Held is the count the ask's Held asked for, absent where it asked none.
type EngineEventRows struct {
	Contract int          `json:"contract"`
	Events   []SpoolEvent `json:"events"`
	More     bool         `json:"more,omitempty"`
	Held     *int         `json:"held,omitempty"`
}

// EngineEventIncrements is the read of a fleet's event rows past a cursor,
// for a reader that keeps the rows up to it. EventsAfter is project's rows
// of kind from from to to after after, every page of them, and held the
// count of those from from to after, after's own row among them; counted is
// false where the engine answered no count, so the reader reads them all
// again.
type EngineEventIncrements interface { //nolint:iface // port: the engine's client implements it and the round's kept read calls it
	EventsAfter(ctx context.Context, project, kind string, from, to time.Time, after EventCursor) (rows []SpoolEvent, held int, counted bool, err error)
}

// EngineEventPages is the read of a fleet's event rows a page at a time, for
// a reader that keeps each row once where it is put and has no use for the
// whole window as one slice. EventsEach hands each in order, oldest first,
// to each; its error ends the read, and is returned.
type EngineEventPages interface { //nolint:iface // port: the engine's client implements it and the round's first kept read calls it
	EventsEach(ctx context.Context, project, kind string, from, to time.Time, each func(page []SpoolEvent) error) error
}
