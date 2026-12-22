package loop

import (
	"maps"
	"sync"
	"time"

	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// auditSure is how long a difference stands, with no event of its agent's
// between, before it is a miss: the event may be on its way.
const auditSure = time.Minute

// Audit counts the events the Engine was never told of. It keeps what the
// events say of each agent, and at each audit holds that against the
// runtime's own word. A round's reading never moves the belief: the safety
// round puts right what an event missed, and would hide the miss.
type Audit struct {
	mu       sync.Mutex
	believed map[string]belief
	doubted  map[string]belief // what the runtime said otherwise, and when first
	from     time.Time         // the last time events were lost for a known reason
	since    time.Time         // what the next audit's time runs from, zero for none
	told     spec.EngineAudit
}

// belief is what an agent was last said to do, and when.
type belief struct {
	is standing
	at time.Time
}

// standing is an agent's state as far as an event moves it.
type standing string

// The standings, "" for one that is no evidence either way.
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

// missedBy is the kind of the event that would have told of was becoming is.
func missedBy(was, is standing) string {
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
func NewAudit() *Audit {
	return &Audit{believed: map[string]belief{}, doubted: map[string]belief{}, told: spec.EngineAudit{ByEvent: map[string]int{}}}
}

// Heard is an event of kind from agent at at. A compaction starts the
// session again: in a turn the turn goes on, and at the prompt the session
// is between two until it has.
func (a *Audit) Heard(agent, kind string, at time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	is, ok := saidBy[kind]
	switch was := a.believed[agent].is; {
	case kind == spec.SpoolSessionStart && was == isWorking, kind == spec.SpoolCompactBefore && was == isWorking:
		is = isWorking
	case kind == spec.SpoolCompactBefore:
		is = ""
	case !ok:
		return
	}
	a.believed[agent] = belief{is, at}
	delete(a.doubted, agent)
}

// Lost is that events up to at were lost and the Engine said so: nothing is
// believed until it is read again.
func (a *Audit) Lost(at time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	clear(a.believed)
	clear(a.doubted)
	a.from = at
}

// Read is the runtime's word on agent, state, as a round begun at asOf read
// it. The first is believed. In an audit, one that differs from what the
// events said is doubted, and where it is so still auditSure later, with no
// event between, Read counts the event missed, says its kind and believes
// the word. One that is no evidence, or that an event moved since, is
// neither.
func (a *Audit) Read(agent string, state statecontract.State, asOf time.Time, audit bool) (missed string) {
	is := standingOf(state)
	a.mu.Lock()
	defer a.mu.Unlock()
	was, believed := a.believed[agent]
	first, doubted := a.doubted[agent]
	switch {
	case is == "" || is == was.is:
		delete(a.doubted, agent)
	case asOf.Before(a.from) || was.at.After(asOf) || believed && !audit && !doubted:
	case !believed || was.is == "":
		a.believed[agent] = belief{is, asOf}
	case !doubted || first.is != is:
		a.doubted[agent] = belief{is, asOf}
	case asOf.Sub(first.at) >= auditSure:
		missed = missedBy(was.is, is)
		a.told.Misses++
		a.told.ByEvent[missed]++
		a.believed[agent] = belief{is, asOf}
		delete(a.doubted, agent)
	}
	return missed
}

// Told is what the audits found so far.
func (a *Audit) Told() *spec.EngineAudit {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.told
	t.ByEvent = maps.Clone(t.ByEvent)
	return &t
}

// Owed is whether an audit is due at at: every past the last, or past the
// first round that found a session alive. One due and not made is owed
// still.
func (a *Audit) Owed(every time.Duration, at time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return every > 0 && !a.since.IsZero() && !at.Before(a.since.Add(every))
}

// Ran is that a round begun at at made the audit.
func (a *Audit) Ran(at time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.told.Audits, a.told.LastAt, a.since = a.told.Audits+1, &at, at
}

// Due is the audit's timers at now: the next audit's while a session lives,
// of the whole fleet, and each doubted agent's second look. An every of 0
// is no audit.
func (a *Audit) Due(live bool, every time.Duration, now time.Time) []spec.Clocked {
	a.mu.Lock()
	defer a.mu.Unlock()
	if every <= 0 {
		clear(a.doubted)
	}
	var due []spec.Clocked
	for agent, d := range a.doubted {
		due = append(due, spec.Clocked{Agent: agent, Rule: spec.ClockAudit, At: d.at.Add(auditSure), Why: agent + " is not as its events left it: the audit's second look"})
	}
	if !live || every <= 0 {
		a.since = time.Time{}
		return due
	}
	if a.since.IsZero() {
		a.since = now
	}
	return append(due, spec.Clocked{Rule: spec.ClockAudit, At: a.since.Add(every), Why: "the audit of what no event told"})
}
