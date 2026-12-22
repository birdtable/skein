package loop

import (
	"maps"
	"sync"
	"time"

	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Audit counts the events the Engine was never told of. It keeps what the
// events say of each agent, and at each audit holds that against a read of
// it. A round's reading never moves the belief: the safety round puts right
// what an event missed, and would hide the miss.
type Audit struct {
	mu       sync.Mutex
	believed map[string]belief
	misses   map[string]int // by the event's kind
	due      time.Time      // the next audit, zero for none
}

// belief is what an agent was last said to do, and when.
type belief struct {
	is standing
	at time.Time
}

// standing is an agent's state as far as an event moves it.
type standing string

// The standings, "" for a state that is no evidence either way.
const (
	isDown     standing = "down"
	isAtPrompt standing = "at its prompt"
	isWorking  standing = "working"
)

// saidBy is the standing each event kind leaves its agent in. A tool call is
// none: a subagent's comes after its agent's turn ended.
var saidBy = map[string]standing{ //nolint:gochecknoglobals // a fixed list, read only
	spec.SpoolSessionStart: isAtPrompt,
	spec.SpoolSessionEnd:   isDown,
	spec.SpoolTurnStart:    isWorking,
	spec.SpoolTurnEnd:      isAtPrompt,
	spec.SpoolTurnError:    isAtPrompt,
}

// standingOf is state's standing: "" where it was not read, waits on a
// person, or is between two.
func standingOf(state statecontract.State) standing {
	switch state {
	case statecontract.Working:
		return isWorking
	case statecontract.Idle:
		return isAtPrompt
	case statecontract.NotStarted, statecontract.Exited, statecontract.StoppedUnexpectedly, statecontract.Done:
		return isDown
	case statecontract.WaitingOnYou, statecontract.Starting, statecontract.Queued, statecontract.StandingDown, statecontract.Held, statecontract.Unknown:
	}
	return ""
}

// missed is the kind of the event that would have told of was becoming is.
func missed(was, is standing) string {
	switch {
	case is == isDown:
		return spec.SpoolSessionEnd
	case was == isDown:
		return spec.SpoolSessionStart
	case is == isWorking:
		return spec.SpoolTurnStart
	}
	return spec.SpoolTurnEnd
}

// NewAudit is an audit that believes nothing yet.
func NewAudit() *Audit { return &Audit{believed: map[string]belief{}, misses: map[string]int{}} }

// Heard is an event of kind from agent at at.
func (a *Audit) Heard(agent, kind string, at time.Time) {
	if is, ok := saidBy[kind]; ok {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.believed[agent] = belief{is, at}
	}
}

// Seed is a round's reading of agent, begun at asOf, taken only where
// nothing is believed of it yet.
func (a *Audit) Seed(agent string, state statecontract.State, asOf time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.believed[agent]; !ok {
		if is := standingOf(state); is != "" {
			a.believed[agent] = belief{is, asOf}
		}
	}
}

// Check is an audit's reading of agent, begun at asOf: one that differs from
// what the events said counts the event missed, and is believed from then
// on. One that was not read is no miss, nor is one an event moved since.
func (a *Audit) Check(agent string, state statecontract.State, asOf time.Time) {
	is := standingOf(state)
	a.mu.Lock()
	defer a.mu.Unlock()
	was, ok := a.believed[agent]
	if is == "" || was.at.After(asOf) {
		return
	}
	if ok && was.is != is {
		a.misses[missed(was.is, is)]++
	}
	a.believed[agent] = belief{is, asOf}
}

// Misses is how many events of each kind the audits found missing.
func (a *Audit) Misses() map[string]int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return maps.Clone(a.misses)
}

// Due is the audit's timer at now: every past the last audit, or past the
// first session's reading, while a session lives. An audit that came due and
// was not made (Ran) is due still.
func (a *Audit) Due(live bool, every time.Duration, now time.Time) []spec.Clocked {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !live || every <= 0 {
		a.due = time.Time{}
		return nil
	}
	if a.due.IsZero() {
		a.due = now.Add(every)
	}
	return []spec.Clocked{{Rule: spec.ClockAudit, At: a.due, Why: "the audit of what no event told"}}
}

// Ran is that the audit due was made.
func (a *Audit) Ran() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.due = time.Time{}
}
