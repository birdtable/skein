package spec

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// A StopHold is why an agent of the fleet Project is held down: By stood it
// down at At, a person's stop when Reason is empty, an idle stand-down
// ("asleep") or a park ("parked") otherwise, For why skein held it ("" for
// none).
type StopHold struct {
	Project, Agent, By, Reason, For string
	At                              time.Time
}

// The scopes of a release.
const (
	// ReleaseNamed releases the agents named, whatever holds them.
	ReleaseNamed = "named"
	// ReleasePersons releases every person's stop of the fleet, and no agent
	// asleep or parked.
	ReleasePersons = "persons"
	// ReleaseWaking releases the agents named that are asleep or parked, and
	// leaves a person's stop.
	ReleaseWaking = "waking"
)

// HoldRows are the stop holds of a fleet. Holds reads every one, sorted by
// agent. PutHolds keeps each of holds in place of its agent's row, and
// with overStops false leaves an agent a person's stop holds as it is, so a
// park or an idle stand-down never outranks a stop. ReleaseHolds takes out
// the rows scope picks (agents is empty for ReleasePersons) and returns
// the agents it released, sorted. A row the record would not keep is
// ErrRefusedRow, and leaves nothing written.
type HoldRows interface {
	Holds(ctx context.Context, project string) ([]StopHold, error)
	PutHolds(ctx context.Context, holds []StopHold, overStops bool) error
	ReleaseHolds(ctx context.Context, project string, agents []string, scope string) ([]string, error)
}

// A fleet's HoldRows on skein-engine's socket: POST EngineHoldsReadPath
// answers the EngineHolds of the fleet an EngineHoldsAsk names, POST
// EngineHoldsPutPath keeps an EngineHoldsPut and POST EngineHoldsReleasePath
// releases an EngineHoldsRelease, answering the agents it released. Each
// opens the fleet's database by name, owned or not, and a row the record
// refuses is a 400.
const (
	EngineHoldsReadPath    = "/holds/read"
	EngineHoldsPutPath     = "/holds/put"
	EngineHoldsReleasePath = "/holds/release"
)

// EngineHold is a StopHold on the socket.
type EngineHold struct {
	Agent  string    `json:"agent"`
	By     string    `json:"by"`
	At     time.Time `json:"at,omitzero"`
	Reason string    `json:"reason,omitempty"`
	For    string    `json:"for,omitempty"`
}

// EngineHoldsAsk names the fleet whose holds are read.
type EngineHoldsAsk struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
}

// EngineHolds is a fleet's holds on the socket.
type EngineHolds struct {
	Contract int          `json:"contract"`
	Project  string       `json:"project"`
	Holds    []EngineHold `json:"holds"`
}

// EngineHoldsPut asks for Holds to be kept in the fleet Project.
type EngineHoldsPut struct {
	Contract  int          `json:"contract"`
	Project   string       `json:"project"`
	Holds     []EngineHold `json:"holds"`
	OverStops bool         `json:"over_stops,omitempty"`
}

// EngineHoldsRelease asks for a release of Scope in the fleet Project.
type EngineHoldsRelease struct {
	Contract int      `json:"contract"`
	Project  string   `json:"project"`
	Agents   []string `json:"agents,omitempty"`
	Scope    string   `json:"scope"`
}

// EngineReleased is the agents a release took out.
type EngineReleased struct {
	Contract int      `json:"contract"`
	Agents   []string `json:"agents"`
}

// HoldsOf is holds on the socket.
func HoldsOf(project string, holds []StopHold) EngineHolds {
	out := EngineHolds{Contract: DoorVersion, Project: project, Holds: make([]EngineHold, 0, len(holds))}
	for _, h := range holds {
		out.Holds = append(out.Holds, EngineHold{Agent: h.Agent, By: h.By, At: h.At, Reason: h.Reason, For: h.For})
	}
	return out
}

// Of is the holds m carries, of its fleet.
func (m EngineHolds) Of() []StopHold { return holdsFrom(m.Project, m.Holds) }

// Of is the holds m asks to keep, of its fleet.
func (m EngineHoldsPut) Of() []StopHold { return holdsFrom(m.Project, m.Holds) }

func holdsFrom(project string, held []EngineHold) []StopHold {
	out := make([]StopHold, 0, len(held))
	for _, h := range held {
		out = append(out, StopHold{Project: project, Agent: h.Agent, By: h.By, At: h.At, Reason: h.Reason, For: h.For})
	}
	return out
}

var (
	holdsMu sync.Mutex                  //nolint:gochecknoglobals // the registry, as seam does for the rest
	holdsAt func(state string) HoldRows //nolint:gochecknoglobals // the registry, as seam does for the rest
)

// RegisterHolds wires at as the build's way to a fleet's stop holds, by the
// state folder, and returns a function that puts back what was wired
// before, for a test's cleanup. A build wires once.
func RegisterHolds(at func(state string) HoldRows) (restore func()) {
	holdsMu.Lock()
	defer holdsMu.Unlock()
	prev := holdsAt
	holdsAt = at
	return func() {
		holdsMu.Lock()
		defer holdsMu.Unlock()
		holdsAt = prev
	}
}

// WiredHolds is the holds under the state folder state, or
// ErrNotRegistered naming them.
func WiredHolds(state string) (HoldRows, error) {
	holdsMu.Lock()
	defer holdsMu.Unlock()
	if holdsAt == nil {
		return nil, fmt.Errorf("the stop holds: %w", ErrNotRegistered)
	}
	return holdsAt(state), nil
}
