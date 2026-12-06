// Package outcome is attribution's rule for how a run ended:
// of the claims its sources make, the one spoken last, the precedence table
// deciding between two spoken at once, and open when there are none. It
// does no I/O: the feeders hand it the claims and record what it decides.
package outcome

import (
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/domain/attribution/contract"
)

// Of is the outcome of a run from its claims. The later claim by time wins;
// at the same time, the source the precedence table (contract.Sources)
// ranks higher; a claim with no time loses to any claim with one, and is
// never guessed into a time. No claim is open, never ok. Two claims alike
// in all of that are decided by kind and ref, so the answer never depends
// on the order they were handed in.
func Of(claims []contract.Claim) contract.Outcome {
	if len(claims) == 0 {
		return contract.Outcome{Kind: contract.KindOpen}
	}
	best := claims[0]
	for _, c := range claims[1:] {
		if beats(c, best) {
			best = c
		}
	}
	return contract.Outcome{Kind: best.Kind, Ref: best.Ref, Source: best.Source, Unread: best.At == nil}
}

// beats is whether claim a outranks claim b.
func beats(a, b contract.Claim) bool {
	switch {
	case a.At != nil && b.At == nil:
		return true
	case a.At == nil && b.At != nil:
		return false
	case a.At != nil && !a.At.Equal(*b.At):
		return a.At.After(*b.At)
	}
	if ra, rb := rank(a.Source), rank(b.Source); ra != rb {
		return ra > rb
	}
	if k := strings.Compare(a.Kind, b.Kind); k != 0 {
		return k > 0
	}
	return a.Ref > b.Ref
}

// rank is a source's place in the precedence table, -1 for one it does
// not list, which any listed source outranks at the same time.
func rank(source string) int {
	return slices.Index(contract.Sources, source)
}
