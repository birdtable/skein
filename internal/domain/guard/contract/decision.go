package contract

import (
	"errors"
	"fmt"
)

// An Outcome is what a guard's decision came to, as the decisions table
// records it (12.2): the call or start let through, refused, or refused
// because a reading could not be taken.
type Outcome string

// A guard's three outcomes.
const (
	Allow  Outcome = "allow"
	Deny   Outcome = "deny"
	Unread Outcome = "unread"
)

// KindGuard is a Decision's kind for a guard's answer, the decisions table's
// 'guard'.
const KindGuard = "guard"

// A Decision is the neutral value every guard's answer becomes, one row of
// The decisions: the kind, the rule that decided (a built-in guard, by
// its name: a start's check, R4, or a tool-call guard, 9.2) or the hook
// that did (a team's [[hook]], never a built-in guard), the outcome, and a
// reason code from
// the guard package's closed list, never text. The words a person reads are
// derived from the code (12.1, principle 10), so the record counts and
// groups refusals by cause.
type Decision struct {
	Kind       string  `json:"kind"`
	RuleKey    string  `json:"rule_key,omitempty"`
	HookName   string  `json:"hook_name,omitempty"`
	Outcome    Outcome `json:"outcome"`
	ReasonCode string  `json:"reason_code,omitempty"`
}

// Guard is the name of the guard that decided: the rule's or the hook's.
func (d Decision) Guard() string {
	if d.RuleKey != "" {
		return d.RuleKey
	}
	return d.HookName
}

// ErrDecision is what a Decision that is not well formed fails with.
var ErrDecision = errors.New("not a guard decision")

// Check is whether d is well formed, before its code is held to a list: a
// guard's kind, one of a rule or a hook and not both, a known outcome, and
// a code wherever the outcome is not allow.
func (d Decision) Check() error {
	switch {
	case d.Kind != KindGuard:
		return fmt.Errorf("%w: kind %q, not %q", ErrDecision, d.Kind, KindGuard)
	case (d.RuleKey == "") == (d.HookName == ""):
		return fmt.Errorf("%w: it names a rule or a hook, one of them (rule %q, hook %q)", ErrDecision, d.RuleKey, d.HookName)
	case d.Outcome != Allow && d.Outcome != Deny && d.Outcome != Unread:
		return fmt.Errorf("%w: outcome %q is not allow, deny or unread", ErrDecision, d.Outcome)
	case d.Outcome != Allow && d.ReasonCode == "":
		return fmt.Errorf("%w: %s's %s carries no reason code", ErrDecision, d.Guard(), d.Outcome)
	}
	return nil
}

// LimitMark begins the reason of a start an account's limit holds back,
// "limit, until 14:40 today (5-hour window resets): ...", so what reads the
// ledger can tell a limit's hold from the others' (the view's top-bar mark).
const LimitMark = "limit, until "
