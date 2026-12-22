package spec

import (
	"context"
	"time"
)

// A LedgerEntry is an action a write of a fleet's rows records on the
// ledger chain of Machine, sealed in the write's own transaction so that
// the line and the row it records commit together or not at all. The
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
	// Ticket is the ticket the action was about, owner/repo#123, when one
	// was named: a note's.
	Ticket string
}

// A LedgerAppender appends one line to the ledger of the fleet project:
// e's action, as the ledger's own words name it, at e.At, now where zero,
// naming e.Machine where it is set. An error where the line was not
// written; a caller that only counts goes on without it.
type LedgerAppender interface {
	AppendLedger(ctx context.Context, project string, e LedgerEntry) error
}

// The actions the Engine's writes record on a fleet's chain.
const (
	// LedgerOrchestrator is a change of where a fleet is orchestrated.
	LedgerOrchestrator = "orchestrator"
	// LedgerGiven is a change of what a Host was given, given_at aside.
	LedgerGiven = "given"
	// LedgerSent is a note posted to an agent's inbox, facts/ledger's Sent.
	LedgerSent = "sent"
	// LedgerOutOfChain is a note delivered between agents of no chain or
	// lane, counted and warned on, never refused: facts/ledger's OutOfChain.
	LedgerOutOfChain = "out-of-chain"
	// LedgerBudgetWarned is a lead told once that an agent's work item came
	// to warn_at of its per_item budget: the item its ticket, the spend and
	// the budget its reason. It stops nothing.
	LedgerBudgetWarned = "budget.warned"
	// LedgerProbeFailed is a machine probe's command that began a failure
	// episode, told to its agent once: the probe and its exit the reason.
	LedgerProbeFailed = "probe.failed"
	// LedgerProbeUnread is a probe's run that read nothing (a program
	// missing, a timeout), told to nobody.
	LedgerProbeUnread = "probe.unread"
	// LedgerDecision is a guard's answer to a hook's question, its outcome
	// and the question's id, once for each question.
	LedgerDecision = "decision"
)

// The other lines about an agent's notes and the operator's focus on it.
const (
	// LedgerWithYou is a park, stop or note held because the operator
	// focused on the agent, or a held note's release: facts/ledger's WithYou.
	LedgerWithYou = "with-you"
	// LedgerNoteLeft is a note posted to an agent skein did not wake:
	// facts/ledger's NoteLeft.
	LedgerNoteLeft = "note left held"
	// LedgerDropped is a held note taken out of an agent's inbox unread:
	// facts/ledger's Dropped.
	LedgerDropped = "dropped"
)

// LedgerNotes is whether action is a line about an agent's notes: one
// posted, counted from outside the agent's chain and lanes, left held,
// dropped, or held with a park or a stop while the operator is focused on
// the agent. It names the agent and says nothing of its run.
func LedgerNotes(action string) bool {
	switch action {
	case LedgerSent, LedgerOutOfChain, LedgerNoteLeft, LedgerDropped, LedgerWithYou:
		return true
	}
	return false
}
