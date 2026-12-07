package spec

import (
	"context"
	"strings"
	"time"
)

// The read of the machine's event rows, those no fleet holds, from
// skein-engine's socket: those of one kind, or of one family of kinds, over
// a span.

// EngineMachineEventsOfKindPath is the read's path.
const EngineMachineEventsOfKindPath = "/machine-events-of-kind"

// EngineMachineEventsAsk asks for the machine's event rows of Kind from From
// to To, inclusive, as KindAsked reads Kind. EngineEventRows answers it.
type EngineMachineEventsAsk struct {
	Contract int       `json:"contract"`
	Kind     string    `json:"kind"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
}

// MachineEventReads is the read of the machine's event rows: those of kind
// (KindAsked) from from to to, inclusive, oldest first. A socket that does
// not answer is ErrEngineDown.
type MachineEventReads interface { //nolint:iface // port: the store and the engine's client implement it, outside this package
	MachineEventsOfKind(ctx context.Context, kind string, from, to time.Time) ([]SpoolEvent, error)
}

// KindAsked is whether an event of kind is one a read of ask answers: every
// kind for "", every kind ask begins for an ask that ends in a dot (the
// outside calls' EdgeKindPrefix), and kind itself otherwise.
func KindAsked(ask, kind string) bool {
	switch {
	case ask == "":
		return true
	case strings.HasSuffix(ask, "."):
		return strings.HasPrefix(kind, ask)
	}
	return kind == ask
}
