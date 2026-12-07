package spec

// What the Host role keeps of its own of a message and of time (HOST-8):
// the message it put into a session on its machine, as a messages row, and
// its own timers, host_timers. Only the Host writes either, into the
// fleet's database on that machine; the Orchestrator's queue, timers and
// deliveries are its own (ORCH-2, ORCH-5).

import (
	"context"
	"errors"
	"time"
)

// The kinds of a Host's timer. A timer is the Host's when it fires with its
// machine alone and acts on one agent there: a wake, a park after idle, a
// ttl's end, a delivery retry into a session, the pause before a crashed
// agent is brought back, and the end of a hold while cut off.
const (
	TimerWake         = "wake"
	TimerParkIdle     = "park_idle"
	TimerTTL          = "ttl"
	TimerDeliverRetry = "deliver_retry"
	TimerCrashPause   = "crash_pause"
	TimerCutOffHold   = "cut_off_hold"
)

// TimerKinds is every kind of a Host's timer.
func TimerKinds() []string {
	return []string{TimerWake, TimerParkIdle, TimerTTL, TimerDeliverRetry, TimerCrashPause, TimerCutOffHold}
}

// A HostTimer is one host_timers row: Kind for Agent of Project on Machine,
// due at FiresAt, set at SetAt, tried Attempts times. Ref tells two timers
// of one kind apart, a retry's message id; "" where the kind has one.
type HostTimer struct {
	Project  string
	Machine  string
	Agent    string
	Kind     string
	Ref      string
	FiresAt  time.Time
	SetAt    time.Time
	Attempts int
}

// HostTimers are a fleet's host_timers rows, as its one writer keeps them.
type HostTimers interface { //nolint:iface // port: the store implements it and the Host calls it, outside this package
	// PutHostTimer writes t over the row of its project, machine, agent,
	// kind and ref.
	PutHostTimer(ctx context.Context, t HostTimer) error
	// HostTimers are project's timers on machine, the first due first.
	HostTimers(ctx context.Context, project, machine string) ([]HostTimer, error)
	// DropHostTimer removes the one row, and is nil where there is none.
	DropHostTimer(ctx context.Context, project, machine, agent, kind, ref string) error
}

// A HostMessage is a message HOST-8 took for To, an agent of Project, from
// From, on Machine, the one it was taken on: its messages row. Delivered is
// when it went into the running session Session; Held, where it was not,
// is why it waits and where, and Delivered is zero. Ticket is the ticket
// it is about, "" where none, which its inbox note carries.
type HostMessage struct {
	ID        string
	Project   string
	Machine   string
	From      string
	To        string
	Text      string
	At        time.Time
	Thread    string
	Ticket    string
	Session   string
	Delivered time.Time
	Held      string
}

// HostMessages are a fleet's messages rows of the messages its Host took.
type HostMessages interface { //nolint:iface // port: the store implements it and the Host calls it, outside this package
	// PutMessage writes m over the row of its ID: a repeat may set
	// Delivered or Held, and never clears Delivered.
	PutMessage(ctx context.Context, m HostMessage) error
}

// ErrNoOutbox is a message for an agent on another machine where this
// Host keeps no outbox to hold it until the link is back.
var ErrNoOutbox = errors.New("this machine keeps no outbox for another machine's agents")

// An Outbox holds what waits for the Orchestrator: here, a message for an
// agent hosted on another machine, until the link is back.
type Outbox interface { //nolint:iface // port: the outbox implements it and the Host calls it, outside this package
	HoldMessage(ctx context.Context, m HostMessage, machine string) error
}

// HostFired takes a Host's timer that is due, for the one that acts on its
// kind: a wake, a park after idle. It is called on every tick while the
// timer's row is there, and taking the same timer again changes nothing;
// the one that acts drops the row once it has, so a restart of the engine
// fires it again.
type HostFired interface { //nolint:iface // port: the Engine's holder implements it and the Host's clock calls it, outside this package
	Fired(ctx context.Context, t HostTimer) error
}

// EngineMessagePath is where skein-engine's socket takes a message for an
// agent of a fleet it owns, for the Host to deliver.
const EngineMessagePath = "/message"

// EngineMessage is a message for To, an agent of Project, from From: ID is
// the sender's send, found again on a repeat, At when it was sent, and
// Ticket the ticket it is about, if any.
type EngineMessage struct {
	Contract int       `json:"contract"`
	Project  string    `json:"project"`
	ID       string    `json:"id"`
	From     string    `json:"from"`
	To       string    `json:"to"`
	Text     string    `json:"text"`
	Thread   string    `json:"thread,omitempty"`
	Ticket   string    `json:"ticket,omitempty"`
	At       time.Time `json:"at"`
}

// EngineDelivered answers it: Delivered and Session where the message went
// into a running session on the engine's machine, Held, why it waits,
// where it did not.
type EngineDelivered struct {
	Contract  int       `json:"contract"`
	Delivered time.Time `json:"delivered,omitzero"`
	Session   string    `json:"session,omitempty"`
	Held      string    `json:"held,omitempty"`
}

// EngineMessages hands a message to skein-engine, whose Host delivers it:
// the message as it was taken, delivered or held. A socket that does not
// answer is ErrEngineDown; a fleet it does not own, or a message it could
// not take, is its refusal.
type EngineMessages interface { //nolint:iface // port: the engine's client implements it and the commands call it, outside this package
	Send(ctx context.Context, m HostMessage) (HostMessage, error)
}
