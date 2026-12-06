// Package authority says what each level of autonomy asks of a change
// before it lands: the proofs, a check by a party other than the builder,
// who approves, and how long a review may take.
package authority

import "time"

// A Requirement is what a level asks of a change. ReviewBudget is 0 where
// a review has no budget and never lapses.
type Requirement struct {
	Proofs       []string
	Checker      bool
	Approvers    []string
	ReviewBudget time.Duration
}

// A Context is who a requirement is asked for: the agent, its kind and its
// state. What a level asks does not depend on it; it is in the
// signature so a rule that does is a change to Required alone.
type Context struct {
	Agent, Kind, State string
}

// Required is what l asks of a change made in c: what its table names, and
// for the base level everything, every proof, an independent check and the
// operator's approval with no budget. The slices it returns are copies.
func Required(l Level, _ Context) Requirement {
	if l.Base {
		return Requirement{Proofs: []string{EveryProof}, Checker: true, Approvers: []string{Operator}}
	}
	return Requirement{
		Proofs:       clone(l.Prove),
		Checker:      l.IndependentCheck,
		Approvers:    clone(l.Approve),
		ReviewBudget: l.ReviewBudget,
	}
}

// clone keeps nil as nil, so a level that names no proof asks for none.
func clone(s []string) []string {
	if s == nil {
		return nil
	}
	return append([]string(nil), s...)
}
