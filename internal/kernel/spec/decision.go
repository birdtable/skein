package spec

import "time"

// What a Decision's Outcome says: decisions.outcome, as far as a hook's
// question can end. DecisionUnread is a question left with a person: nothing
// here reads what they answer.
const (
	DecisionAllow  = "allow"
	DecisionDeny   = "deny"
	DecisionUnread = "unread"
	// DecisionAnswered is a question an agent up the chain answered while
	// nobody watched (skein send --decides): its line on the chain reads
	// "answered <ask>".
	DecisionAnswered = "answered"
)

// An EventPut is one event to write and the payload it brings, nil where its
// data fits its row.
type EventPut struct {
	Event   SpoolEvent
	Payload []byte
}

// A Decision is one guard's answer to a hook's question: one row of the
// record's decisions. A "" Run, Rule, Hook or Agent is none, and the zero Asked or
// Decided is a time nobody read.
type Decision struct {
	ID      string // the question's own id: put again it is the same row
	Project string
	Machine string // the machine that decided
	Agent   string // the agent whose hook asked, "" where its launch named none
	Run     string
	Rule    string // the rule that decided
	Hook    string // the event asked about
	Outcome string // DecisionAllow, DecisionDeny or DecisionUnread
	Asked   time.Time
	Decided time.Time // zero while it waits
}
