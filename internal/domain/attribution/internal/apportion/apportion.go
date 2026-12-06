// Package apportion splits one step's exact cost over its causes (12.2
// cost_lines, 12.1 principle 8), so the lines sum to the step to the last
// token. The engine's and the team's shares are weights of the step's whole,
// bytes or milliseconds; each column is split by largest-remainder rounding,
// and the work cause takes what is left of the step after them, never less
// than nothing. It does no I/O.
package apportion

import (
	"fmt"
	"math/bits"

	"github.com/birdtable/skein/internal/domain/attribution/contract"
)

// The methods a line carries (12.2 cost_lines.method).
const (
	// Exact is a line that is the step's whole cost: nothing was split.
	Exact = "exact"
	// Apportioned is a line that is a share of the step's cost, by Basis.
	Apportioned = "apportioned"
)

// The bases a split is made on (12.2 cost_lines.basis).
const (
	// BytesShare splits by the bytes each cause put into the step.
	BytesShare = "bytes_share"
	// MsShare splits by the milliseconds each cause took.
	MsShare = "ms_share"
)

// A Cost is a step's numbers, or one line's share of them.
type Cost struct {
	TokensIn, TokensOut, CacheRead, CacheWrite, Ms int64
}

// columns are c's numbers in a fixed order, for a split column by column.
func (c Cost) columns() [5]int64 {
	return [5]int64{c.TokensIn, c.TokensOut, c.CacheRead, c.CacheWrite, c.Ms}
}

// columnNames are the columns' names, in columns' order, for an unread.
func columnNames() [5]string {
	return [5]string{"tokens_in", "tokens_out", "cache_read", "cache_write", "ms"}
}

func costOf(v [5]int64) Cost {
	return Cost{TokensIn: v[0], TokensOut: v[1], CacheRead: v[2], CacheWrite: v[3], Ms: v[4]}
}

// A Share is one engine or team cause's part of a step: Weight of the
// step's whole, in the split's basis.
type Share struct {
	Cause  contract.Cause
	Weight int64
}

// A Line is one cause's share of the step's cost, and how it was had.
type Line struct {
	Cause  contract.Cause
	Cost   Cost
	Method string // Exact or Apportioned
	Basis  string // the split's basis, "" for an exact line
}

// A Split is a step's lines: each share's in the order given, then work's,
// last. Unread says what was capped or could not be read, "" for nothing.
type Split struct {
	Lines  []Line
	Unread string
}

// Apportion splits step over shares, each a weight of whole in basis. The
// lines sum to step in every column, and none is negative. Shares that add
// up to more than whole are capped in their order, so the last ones take
// what is left, and the excess is named in Unread; a negative weight is
// none. With no weight to split by, the step is work's alone, exact.
func Apportion(step Cost, whole int64, shares []Share, basis string) Split {
	var s Split
	weights, unread := capped(whole, shares)
	s.Unread = unread
	cols := step.columns()
	for i, v := range cols {
		if v < 0 {
			s.Unread = join(s.Unread, fmt.Sprintf("the step's %s is %d, read as 0", columnNames()[i], v))
			cols[i] = 0
		}
	}
	work := contract.Cause{Kind: contract.KindWork}
	var total int64
	for _, w := range weights {
		total += w
	}
	if total == 0 {
		for _, sh := range shares {
			s.Lines = append(s.Lines, Line{Cause: sh.Cause, Method: Apportioned, Basis: basis})
		}
		method, b := Exact, ""
		if len(shares) > 0 {
			method, b = Apportioned, basis
		}
		s.Lines = append(s.Lines, Line{Cause: work, Cost: costOf(cols), Method: method, Basis: b})
		return s
	}
	parts := make([][5]int64, len(weights))
	for c, v := range cols {
		for i, n := range largestRemainder(v, weights, total) {
			parts[i][c] = n
		}
	}
	for i, sh := range shares {
		s.Lines = append(s.Lines, Line{Cause: sh.Cause, Cost: costOf(parts[i]), Method: Apportioned, Basis: basis})
	}
	s.Lines = append(s.Lines, Line{Cause: work, Cost: costOf(parts[len(shares)]), Method: Apportioned, Basis: basis})
	return s
}

// capped is the weights a split is made by: each share's, capped so the
// shares take no more than whole, then work's, what is left of whole. The
// unread names what was capped, "" for nothing.
func capped(whole int64, shares []Share) ([]int64, string) {
	left := max(whole, 0)
	weights := make([]int64, 0, len(shares)+1)
	var asked, unread string
	var excess int64
	for _, sh := range shares {
		w := sh.Weight
		if w < 0 {
			unread = join(unread, fmt.Sprintf("%s's weight %d is negative, read as 0", sh.Cause, w))
			w = 0
		}
		take := min(w, left)
		excess += w - take
		left -= take
		weights = append(weights, take)
	}
	if excess > 0 {
		asked = fmt.Sprintf("the engine and team shares are %d more than the step's whole %d: capped, and the excess is unread", excess, max(whole, 0))
	}
	return append(weights, left), join(asked, unread)
}

// largestRemainder splits v over weights, which sum to total (> 0), so the
// parts sum to v exactly and each is within 1 of its exact share: every part
// takes its share rounded down, and the units left go one each to the parts
// with the largest remainders, the earlier first on a tie.
func largestRemainder(v int64, weights []int64, total int64) []int64 {
	parts := make([]int64, len(weights))
	rems := make([]uint64, len(weights))
	var given int64
	for i, w := range weights {
		parts[i], rems[i] = mulDiv(v, w, total)
		given += parts[i]
	}
	for left := v - given; left > 0; left-- {
		best := -1
		for i, r := range rems {
			if weights[i] > 0 && (best < 0 || r > rems[best]) {
				best = i
			}
		}
		parts[best]++
		rems[best] = 0
	}
	return parts
}

// mulDiv is v*w/total and its remainder, in 128 bits so no product
// overflows. v, w and total are never negative, Apportion reads a negative
// as 0 first, and w is at most total, so the quotient is at most v.
func mulDiv(v, w, total int64) (int64, uint64) {
	hi, lo := bits.Mul64(uint64(v), uint64(w)) //nolint:gosec // v and w are never negative
	q, r := bits.Div64(hi, lo, uint64(total))  //nolint:gosec // total is above 0, and hi below it since w <= total
	return int64(q), r                         //nolint:gosec // q is at most v, an int64
}

// join is a and b, each said once, "" for neither.
func join(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + "; " + b
}
