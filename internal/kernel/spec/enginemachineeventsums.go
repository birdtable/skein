package spec

import (
	"context"
	"strings"
	"time"
)

// The sums of the machine's events, those no fleet holds, from
// skein-engine's socket: how many there are and the latest of them, for
// each kind, adapter, op, outcome and reason, over a span. A week of
// outside calls is a million rows on a busy machine; its sums are a few
// lines, which one answer always holds.

// EngineMachineEventSumsPath is the read's path.
const EngineMachineEventSumsPath = "/machine-event-sums"

// EngineMachineEventSumsAsk asks for the sums of the machine's events of
// Kind from From to To, inclusive, as KindAsked reads Kind. EngineEventSums
// answers it.
type EngineMachineEventSumsAsk struct {
	Contract int       `json:"contract"`
	Kind     string    `json:"kind"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
}

// An EventSum is how many events of a span share a kind and the adapter,
// op, outcome and reason their data names, "" where it names none, and when
// the latest of them was.
type EventSum struct {
	Kind    string    `json:"kind"`
	Adapter string    `json:"adapter,omitempty"`
	Op      string    `json:"op,omitempty"`
	Outcome Outcome   `json:"outcome,omitempty"`
	Reason  string    `json:"reason,omitempty"`
	Count   int       `json:"count"`
	Latest  time.Time `json:"latest"`
}

// EngineEventSums answers EngineMachineEventSumsAsk: the sums, a list even
// where there are none.
type EngineEventSums struct {
	Contract int        `json:"contract"`
	Sums     []EventSum `json:"sums"`
}

// MachineEventSums is the read of the sums of the machine's events: those
// of kind (KindAsked) from from to to, inclusive, latest first. A socket
// that does not answer is ErrEngineDown.
type MachineEventSums interface { //nolint:iface // port: the store and the engine's client implement it, outside this package
	MachineEventSums(ctx context.Context, kind string, from, to time.Time) ([]EventSum, error)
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
