// Package fake is an Accounts reader held in memory, for the contract suite
// and for tests that need an account without a switcher or a login.
package fake

import (
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Accounts answers from what it was given. A label or a session it was given
// nothing for is unread, with a reason, never a zero (R5).
type Accounts struct {
	// Quotas are the accounts it can read, by label. A Quota with None set
	// is a declared answer: the account has no limit to read.
	Quotas map[string]spec.Quota
	// Bases are what paid for a session, by session id.
	Bases map[string]spec.Basis
	// Known are the classes it lists.
	Known []spec.Class
	// Others are the accounts each home's starts could move to, by the
	// home's label, and Switched the homes whose starts it moves.
	Others   map[string][]spec.Quota
	Switched map[string]bool
	// Unmanaged are the homes no switcher manages, each with why.
	Unmanaged map[string]string
}

var _ spec.Accounts = (*Accounts)(nil)

// Reading is the account's room, or ErrUnread naming the label.
func (a *Accounts) Reading(label string) (spec.Quota, error) {
	q, ok := a.Quotas[label]
	if !ok {
		return spec.Quota{}, fmt.Errorf("%w: no reading for account %q", spec.ErrUnread, label)
	}
	return q, nil
}

// Classes lists the billing classes it knows, a copy.
func (a *Accounts) Classes() []spec.Class { return slices.Clone(a.Known) }

// Basis is what paid for the session, or ErrUnread where its home is unknown.
func (a *Accounts) Basis(session string) (spec.Basis, error) {
	b, ok := a.Bases[session]
	if !ok {
		return spec.Basis{}, fmt.Errorf("%w: no home known for session %q", spec.ErrUnread, session)
	}
	return b, nil
}

// Movable is the accounts a home's starts could move to: ErrUnmanaged for a
// home it was told is unmanaged, ErrUnread for one it was given no reading
// for, and its Others and Switched for the rest.
func (a *Accounts) Movable(label string) ([]spec.Quota, bool, error) {
	if why, ok := a.Unmanaged[label]; ok {
		return nil, false, fmt.Errorf("%w: %s", spec.ErrUnmanaged, why)
	}
	if _, ok := a.Quotas[label]; !ok {
		return nil, false, fmt.Errorf("%w: no reading for account %q", spec.ErrUnread, label)
	}
	return slices.Clone(a.Others[label]), a.Switched[label], nil
}
