package contract

import (
	"context"
	"strconv"

	"github.com/birdtable/skein/internal/kernel/seam"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A State is one of the eleven, or Unknown.
type State string

// The eleven states, in the design's order, and Unknown, which is not one of
// them: a session skein could not read has no state at all.
const (
	Working      State = "working"
	WaitingOnYou State = "waiting on you"
	Idle         State = "idle"
	Starting     State = "starting"
	Queued       State = "queued"
	StandingDown State = "standing down"
	// Held is an agent a person stopped (skein stop, the holds table), which
	// only start or up brings back. "paused" is the project's phase, never
	// an agent's state.
	Held                State = "held by you"
	Exited              State = "exited"
	StoppedUnexpectedly State = "stopped unexpectedly"
	Done                State = "done"
	// NotStarted is a reading: declared, and the agent's ledger and
	// transcripts were both read and hold nothing for it. Unknown is the
	// lack of one.
	NotStarted State = "not started"
	Unknown    State = "unknown"
)

// All is the eleven states, for the legend, a new slice each call.
func All() []State {
	return []State{Working, WaitingOnYou, Idle, Starting, Queued, StandingDown, Held, Exited, StoppedUnexpectedly, Done, NotStarted}
}

// MidTurn is whether the session is in a turn: Working.
func (s State) MidTurn() bool { return s == Working }

// Running is whether the state is drawn as a solid disc: a session is up.
// The not-running states are hollow, and Unknown is neither.
func (s State) Running() bool {
	switch s {
	case Working, WaitingOnYou, Idle, Starting, StandingDown:
		return true
	default:
		return false
	}
}

// The status ladder (R5): where an agent's status is read
// from, highest first. The highest rung the runtime reached speaks; a lower
// rung speaks only when every rung above it is silent or unread; and when
// none speaks the status is unknown, never idle. A rung that could not be
// read falls to the next one and is named in the reason, never taken for a
// quiet session. internal/domain/state's Resolve climbs it.

// A Rung is one step of the ladder. A lower value is a higher rung.
type Rung int

const (
	// RungHooks is the runtime's hook events: what it said about itself as
	// it happened.
	RungHooks Rung = iota
	// RungStream is the runtime's stream or server API: what it says when
	// asked (the session list it prints).
	RungStream
	// RungProcess is the process table: whether the process runs, and
	// nothing about what it is doing.
	RungProcess
)

// Rungs is the ladder, highest first.
func Rungs() []Rung { return []Rung{RungHooks, RungStream, RungProcess} }

// String is the rung's name, as a reason says it.
func (r Rung) String() string {
	switch r {
	case RungHooks:
		return "hooks"
	case RungStream:
		return "stream"
	case RungProcess:
		return "process table"
	}
	return "rung " + strconv.Itoa(int(r))
}

// A Reading is what one rung gave: silent (nothing to say), unread (Err),
// or a state. On the process rung a reading speaks only of the process: Gone
// for one that has exited, and otherwise none, since a running process says
// nothing of what it is doing.
type Reading struct {
	// Spoke is whether the rung had something to say.
	Spoke bool
	// State is what it said, when it spoke.
	State State
	// Err is why the rung could not be read; it then neither spoke nor was
	// silent.
	Err error
}

// A Resolution is the status the ladder gives, the rung that gave it, and
// why.
type Resolution struct {
	State State
	// Rung is the rung that spoke; Spoke is false when none did.
	Rung  Rung
	Spoke bool
	// Why names the rungs that could not be read above the one that spoke,
	// or every one when none spoke.
	Why string
}

// A Source is where the session list comes from: a runtime's own list and
// records (a runtime adapter's, under internal/adapters/runtime), or FakeSource in a test.
// What it could not read is a Read with Err, never a session left out.
type Source interface {
	Name() string
	Sessions(ctx context.Context) ([]spec.SessionRead, error)
}

// Sources are the session sources a command reads, by name, in order. A
// second runtime is one more Add (docs/extending.md).
type Sources = seam.Registry[Source]

// FakeSource answers what it is set to.
type FakeSource struct {
	ID    string
	Reads []spec.SessionRead
	Err   error
}

// Name is f.ID.
func (f FakeSource) Name() string { return f.ID }

// Sessions are f.Reads and f.Err.
func (f FakeSource) Sessions(context.Context) ([]spec.SessionRead, error) { return f.Reads, f.Err }
