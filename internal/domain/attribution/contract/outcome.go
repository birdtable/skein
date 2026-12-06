package contract

import "time"

// What a run's outcome is decided from, and the outcome decided: the sources that speak of a run's end
// disagree in time, so the one that speaks last is the outcome, and a run
// none speaks of is open, never guessed.

// The sources that claim an outcome, in their precedence:
// at the same time, a later source in this list outranks an earlier one,
// as the forge's merge outranks the ledger's close.
const (
	SourceLedger = "ledger" // skein's own ledger: a close, a refused stop
	SourceRunLog = "runlog" // the run logs: a proof, a failed gate
	SourceForge  = "forge"  // the forge: a pull request merged or closed
)

// Sources are the precedence table, lowest first.
var Sources = []string{SourceLedger, SourceRunLog, SourceForge}

// KindOpen is the outcome of a run no source has closed: open, never ok.
const KindOpen = "open"

// A Claim is one source's word on how a run ended.
type Claim struct {
	// Source is one of the Source words.
	Source string
	// Kind is the outcome the source names, in its own words (an open kind:
	// closed, refused, proven, failed_gate, merged, ...).
	Kind string
	// Ref is what the claim points at: a pull request, a commit, a run log's
	// line; "" for none.
	Ref string
	// At is when the source spoke, nil when that could not be read: a
	// claim with no time is never given one.
	At *time.Time
}

// An Outcome is a run's outcome decided from its claims.
type Outcome struct {
	// Kind is the winning claim's kind, KindOpen for none.
	Kind string
	// Ref and Source are the winning claim's, "" for an open run.
	Ref, Source string
	// Unread is an outcome whose claim had no time: it won only because no
	// claim with a time was there.
	Unread bool
}

// Open is whether no source closed the run.
func (o Outcome) Open() bool { return o.Kind == KindOpen }
