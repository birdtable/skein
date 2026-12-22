package loop

import (
	"time"

	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Silence keeps a timer for each agent believed to be working, put off by
// each of its events: when it comes due the agent is read once, which finds
// a stop that was lost, a session that hung or one that died unseen. After
// is [engine] silence_read, 0 for no such read.
type Silence struct {
	Timers *Timers
	After  func() time.Duration
}

// silenceSource is the source of Silence's timers.
const silenceSource = "silence"

// worksOn are the event kinds that say their agent works. A sample, a
// guard's answer or a turn's end says nothing of the kind.
var worksOn = map[string]bool{ //nolint:gochecknoglobals // a fixed list, read only
	spec.SpoolTurnStart:     true,
	spec.SpoolToolBefore:    true,
	spec.SpoolToolAfter:     true,
	spec.SpoolToolFailed:    true,
	spec.SpoolSubagentStart: true,
	spec.SpoolSubagentEnd:   true,
	spec.SpoolMessageSent:   true,
}

// Works is whether an event of kind says that its agent works.
func Works(kind string) bool { return worksOn[kind] }

// Heard is an event of kind from agent at at. It reads nothing.
func (s Silence) Heard(agent, kind string, at time.Time) {
	if after := s.After(); after > 0 && Works(kind) {
		s.Timers.Later(silenceSource, silent(agent, at.Add(after)))
	}
}

// Read is a reading of agent made at asOf: its state, and its last event's
// time. One that works is read again for its silence only once, so a last
// event already After old sets no timer. One that does not work has none,
// unless an event newer than asOf set it, and one whose state was not read
// keeps what it has (R5).
func (s Silence) Read(agent string, state statecontract.State, last, asOf time.Time) {
	after := s.After()
	switch {
	case after <= 0:
		s.Timers.Set(silenceSource, nil, nil) // off for every agent, read by this round or not
		return
	case state == statecontract.Unknown:
		return
	case state != statecontract.Working:
		s.Timers.Drop(silenceSource, silent(agent, asOf.Add(after)))
		return
	}
	if at := last.Add(after); at.After(asOf) {
		s.Timers.Later(silenceSource, silent(agent, at))
	}
}

// silent is agent's timer at at.
func silent(agent string, at time.Time) spec.Clocked {
	return spec.Clocked{Agent: agent, Rule: spec.ClockSilenceRead, At: at, Why: agent + " works, and nothing was heard of it for silence_read"}
}
