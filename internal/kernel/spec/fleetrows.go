package spec

import (
	"errors"
	"time"
)

// The rows a fleet's Orchestrator keeps in the fleet's database, one type
// per table of the record: who orchestrates the fleet (fleet_orchestrator),
// what the fleet still has to do (queue) and its timers (timers). Each is
// written over as it changes.

// Where a fleet's Orchestrator runs: fleet_orchestrator.place.
const (
	PlaceMachine = "machine"
	PlaceServer  = "server"
)

// An Orchestrator is the one place that orchestrates a fleet: one row of
// the record's fleet_orchestrator.
type Orchestrator struct {
	Project string
	Place   string // PlaceMachine or PlaceServer
	Machine string // the machine, when Place is PlaceMachine; "" otherwise
	Since   time.Time
	// HandedFrom is the machine that orchestrated before, "" when none did.
	HandedFrom string
	// Protocol is the message version it speaks to its hosts, above 0.
	Protocol int
}

// A Queued is one thing a fleet still has to do: one row of the record's
// queue. Seq orders it within the fleet; the zero NotBefore is no earliest
// time, and "" WorkItem and Machine are none.
type Queued struct {
	Project   string
	Seq       int64
	Action    string // start, wake, park or send
	Agent     string
	WorkItem  string
	Machine   string
	NotBefore time.Time
	State     string // waiting, held (by the Host of Machine), sent or done
	Attempts  int
	CreatedAt time.Time
}

// A Timer is one timer of a fleet: one row of the record's timers. Every 0
// fires once; the zero LastFiredAt has not fired yet, and "" Agent is for no
// one agent.
type Timer struct {
	Project     string
	Name        string
	Every       time.Duration
	FiresAt     time.Time
	Action      string
	Agent       string
	LastFiredAt time.Time
}

// ErrRefusedRow is a fleet's row the record refuses as it was given: a
// value one of its tables' checks does not allow, or a row of no fleet.
var ErrRefusedRow = errors.New("the record refuses the row as given")
