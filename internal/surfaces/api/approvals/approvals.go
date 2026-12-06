// Package approvals is the Approvals API: the
// decisions waiting on a person, a decision made, and an answer to a
// needs-input. A person calls it under their own identity, and the CLI or
// the server runs the skein command for them (ruling 20). Its shapes are
// fixed now so every form compiles against the final signatures; every
// call returns NotServed
// (notserved.go).
package approvals

import (
	"context"
	"time"
)

// API is the Approvals API.
type API interface {
	// Pending are the decisions not yet decided, as filter narrows them.
	Pending(ctx context.Context, filter Filter) ([]Decision, error)
	// Decide decides one, bound to the digest it was shown. A digest that
	// no longer matches is refused, and the decision given back voided.
	Decide(ctx context.Context, id ID, outcome Outcome, boundTo Digest, reason Reason) (Decision, error)
	// Answer answers a needs-input with text.
	Answer(ctx context.Context, id ID, text string) (Decision, error)
}

// ID names one decision.
type ID string

// Outcome is how a decision went.
type Outcome string

// The outcomes.
const (
	Approve  Outcome = "approve"
	Reject   Outcome = "reject"
	Answered Outcome = "answered"
)

// Digest is the digest of what a decision was shown, which it binds to.
type Digest string

// Reason is a reason code for a decision.
type Reason string

// Filter narrows the pending decisions by their keys; "" is any.
type Filter struct {
	Project, Agent, Run string
}

// Decision is one row of the decisions table, with the ledger line its
// decision wrote. DecidedAt is zero while it is pending, and Voided is a
// decision whose digest moved before it was decided.
type Decision struct {
	ID        ID
	BoundTo   Digest
	Outcome   Outcome
	Reason    Reason
	DecidedAt time.Time
	Voided    bool
	Ledger    string
}
