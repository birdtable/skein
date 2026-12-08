// Package guard holds the checks on a start: each a Guard behind one
// interface, asked in order, each saying how it fails. A guard reads
// and never acts: it starts, switches and writes nothing. fleet.go holds
// the cap, the share, a kind's max, the phase, the machine cap, memory and
// the disk; account.go the account. docs/extending.md says how to add one.
package guard

import (
	"context"

	"github.com/birdtable/skein/internal/domain/guard/contract"
)

// Registry is the guards a command asks, in order (contract.Registry).
type Registry = contract.Registry

// Check is contract.Check: every guard in r asked, in order, every verdict
// and the first refusal's.
func Check(ctx context.Context, r *Registry, s contract.Start) (first *contract.Verdict, all []contract.Verdict) {
	return contract.Check(ctx, r, s)
}

// Fake is a guard that answers what it is set to, for the tests of the
// planner above.
type Fake struct {
	Called  []contract.Start
	Verdict contract.Verdict
	ID      string
}

// Name is f.ID, or "fake".
func (f *Fake) Name() string {
	if f.ID == "" {
		return "fake"
	}
	return f.ID
}

// Check records s and answers f.Verdict.
func (f *Fake) Check(_ context.Context, s contract.Start) contract.Verdict {
	f.Called = append(f.Called, s)
	return f.Verdict
}
