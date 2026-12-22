package ui

import (
	"slices"

	"github.com/birdtable/skein/internal/kernel/reasons"
)

// The results an agent's line in a --json run of an agent's verb says: one
// closed set, a word each.
const (
	ResultPlanned    = "planned" // a dry run's: --apply would do it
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
	return []string{ResultPlanned, ResultStarted, ResultResumed, ResultQueued, ResultStopped, ResultParked,
		ResultSent, ResultHeld, ResultNotStarted, ResultNotStopped, ResultRefused}
}

// Fell is whether result is of an agent the verb did not do its work for,
// which always has a reason.
func Fell(result string) bool {
	return slices.Contains([]string{ResultQueued, ResultHeld, ResultNotStarted, ResultNotStopped, ResultRefused}, result)
}

// An Outcome is what an agent's verb came to for one agent: its result, and
// the cause where it has one.
type Outcome struct {
	Name   string
	Result string
	Reason reasons.Token
}

// Outcomes are what this run's verb came to, agent by agent, in the order
// told, Fleet is the roster's project they are of, and Agent the one agent a
// run made the name of itself (an instance's): what a --json run of an
// agent's verb answers once it ends.
var (
	Outcomes []Outcome //nolint:gochecknoglobals // one run's, as Ended is
	Fleet    string    //nolint:gochecknoglobals // one run's, as Ended is
	Agent    string    //nolint:gochecknoglobals // one run's, as Ended is
)

// AddOutcome records what the run came to for the agent name: result, and why
// where a cause is known. An agent has one: a later one (a restart's start,
// after its close) stands in the place of the one before it.
func AddOutcome(name, result string, why reasons.Token) {
	o := Outcome{Name: name, Result: result, Reason: why}
	if i := slices.IndexFunc(Outcomes, func(x Outcome) bool { return x.Name == name }); i >= 0 {
		Outcomes[i] = o
		return
	}
	Outcomes = append(Outcomes, o)
}
