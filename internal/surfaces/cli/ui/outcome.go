package ui

import "github.com/birdtable/skein/internal/kernel/reasons"

// The results an agent's line in a --json run of an agent's verb says: one
// closed set, a word each.
const (
	ResultStarted    = "started"
	ResultResumed    = "resumed"
	ResultQueued     = "queued"
	ResultStopped    = "stopped"
	ResultParked     = "parked"
	ResultSent       = "sent"
	ResultHeld       = "held"
	ResultNotStarted = "not_started"
	ResultNotStopped = "not_stopped"
	ResultRefused    = "refused"
)

// Results is the closed set, in the order above.
func Results() []string {
	return []string{ResultStarted, ResultResumed, ResultQueued, ResultStopped, ResultParked,
		ResultSent, ResultHeld, ResultNotStarted, ResultNotStopped, ResultRefused}
}

// An Outcome is what an agent's verb came to for one agent: its result, and
// the cause where it has one.
type Outcome struct {
	Name   string
	Result string
	Reason reasons.Token
}

// Outcomes are what this run's verb came to, agent by agent, in the order
// told, and Fleet is the roster's project they are of: what a --json run of
// an agent's verb answers once it ends.
var (
	Outcomes []Outcome //nolint:gochecknoglobals // one run's, as Ended is
	Fleet    string    //nolint:gochecknoglobals // one run's, as Ended is
)

// AddOutcome records what the run came to for the agent name: result, and why
// where a cause is known.
func AddOutcome(name, result string, why reasons.Token) {
	Outcomes = append(Outcomes, Outcome{Name: name, Result: result, Reason: why})
}
