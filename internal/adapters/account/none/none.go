// Package none is the Accounts reader for a home or a class [accounts]
// declares no reader for (ruling 51): its answer is none, a declared
// answer that the account guard does not apply, never an absence the guard
// guesses from a nil and never unread (R5). It reads nothing, and holds no
// credential (R6).
package none

import (
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Accounts answers none for the homes it was given. A label it was not
// given is not its to answer, and is unread with a reason.
type Accounts struct {
	// Homes are the labels of the homes no reader is declared for.
	Homes []string
	// Declared are the billing classes [accounts] declares for them.
	Declared []spec.Class
}

var _ spec.Accounts = (*Accounts)(nil)

// Reading is none for one of its homes: no reader is declared, so there is
// no limit to read. Any other label is ErrUnread, naming it.
func (a *Accounts) Reading(label string) (spec.Quota, error) {
	if !slices.Contains(a.Homes, label) {
		return spec.Quota{}, fmt.Errorf("%w: account %q is not a home without a reader", spec.ErrUnread, label)
	}
	return spec.Quota{None: true}, nil
}

// Classes are the homes' declared classes, a copy.
func (a *Accounts) Classes() []spec.Class { return slices.Clone(a.Declared) }

// Basis is unread: with no reader, nothing says which home a session ran
// in, so nothing says what paid for it.
func (*Accounts) Basis(session string) (spec.Basis, error) {
	return spec.Basis{}, fmt.Errorf("%w: no reader is declared, so what paid for session %q is not read", spec.ErrUnread, session)
}

// Movable is ErrUnmanaged for one of its homes: no reader is declared, so
// no switcher moves its starts. Any other label is ErrUnread, naming it.
func (a *Accounts) Movable(label string) ([]spec.Quota, bool, error) {
	if !slices.Contains(a.Homes, label) {
		return nil, false, fmt.Errorf("%w: account %q is not a home without a reader", spec.ErrUnread, label)
	}
	return nil, false, fmt.Errorf("%w: no account reader is declared for %s", spec.ErrUnmanaged, label)
}

// probe: a comment only, for the path-scoped test run.
