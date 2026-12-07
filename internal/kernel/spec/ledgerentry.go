package spec

import "time"

// A LedgerEntry is an action a write of a fleet's rows records on the
// ledger chain of Machine, sealed in the write's own transaction so that
// the line and the row it records commit together or not at all (D48). The
// store fills the rest of the line: the fleet, the schema, the line's place
// on the chain and its hashes. Reason is redacted before the line is
// sealed.
type LedgerEntry struct {
	Machine string
	At      time.Time
	Action  string
	Reason  string
	// Agent is the agent the action was about, "" for the fleet's own.
	Agent string
	// By is who asked for it: an agent, or operator; "" for the Engine.
	By string
}

// The actions the Engine's writes record on a fleet's chain.
const (
	// LedgerOrchestrator is a change of where a fleet is orchestrated.
	LedgerOrchestrator = "orchestrator"
	// LedgerGiven is a change of what a Host was given, given_at aside.
	LedgerGiven = "given"
)
