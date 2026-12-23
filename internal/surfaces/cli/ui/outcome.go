package ui

import (
	"slices"
	"sync"

	"github.com/birdtable/skein/internal/kernel/reasons"
)

// The results an agent's line in a --json run of an agent's verb says: one
// closed set, a word each.
const (
	ResultPlanned    = "planned" // a dry run's: the command would do it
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

// Fleet is the roster's project a run's outcomes are of, and Agent the one
// agent a run made the name of itself (an instance's): what a --json run of
// an agent's verb answers once it ends.
var (
	Fleet Word[string] //nolint:gochecknoglobals // one run's, as Ended is
	Agent Word[string] //nolint:gochecknoglobals // one run's, as Ended is
)

// outcomes are what this run's verb came to, agent by agent, in the order
// told. A worker's rounds and Commands may each add one.
var (
	outcomesMu sync.Mutex //nolint:gochecknoglobals // guards outcomes
	outcomes   []Outcome  //nolint:gochecknoglobals // one run's, as Ended is
)

// Outcomes is a copy of what this run's verb came to so far.
func Outcomes() []Outcome {
	outcomesMu.Lock()
	defer outcomesMu.Unlock()
	return slices.Clone(outcomes)
}

// SwapOutcomes puts to in the place of the run's outcomes, and answers them.
func SwapOutcomes(to []Outcome) []Outcome {
	outcomesMu.Lock()
	defer outcomesMu.Unlock()
	was := outcomes
	outcomes = to
	return was
}

// AddOutcome records what the run came to for the agent name: result, and why
// where a cause is known. An agent has one: a later one (a restart's start,
// after its close) stands in the place of the one before it.
func AddOutcome(name, result string, why reasons.Token) {
	outcomesMu.Lock()
	defer outcomesMu.Unlock()
	o := Outcome{Name: name, Result: result, Reason: why}
	if i := slices.IndexFunc(outcomes, func(x Outcome) bool { return x.Name == name }); i >= 0 {
		outcomes[i] = o
		return
	}
	outcomes = append(outcomes, o)
}
