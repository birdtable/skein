//go:build cgo

package store

// What a given put records on the ledger chain: the kinds it changed, the
// times they were given aside, so that a Host given the same copies every
// round adds no line.

import (
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// givenChanged is the line a put of g records over held, what the fleet
// held before it, and whether it records one: a line naming each kind g
// changed with how many rows it now holds, "leases 2, limits 1", at the
// latest time among the rows put of those kinds. A kind g leaves (nil) is
// not compared, and a put that changes nothing records nothing. A put that
// only clears kinds has no row with a time, and is at the time it was put.
func givenChanged(held, g spec.Given) (spec.LedgerEntry, bool) {
	var c changes
	kindChanged(&c, "config", held.Config, g.Config, func(r spec.GivenConfig) (spec.GivenConfig, time.Time) {
		at := r.At
		r.At = time.Time{}
		return r, at
	})
	kindChanged(&c, "leases", held.Leases, g.Leases, func(r spec.GivenLease) (spec.GivenLease, time.Time) {
		at := r.At
		r.At = time.Time{}
		return r, at
	})
	kindChanged(&c, "limits", held.Limits, g.Limits, func(r spec.GivenLimit) (spec.GivenLimit, time.Time) {
		at := r.At
		r.At = time.Time{}
		return r, at
	})
	kindChanged(&c, "approvals", held.Approvals, g.Approvals, func(r spec.GivenApproval) (spec.GivenApproval, time.Time) {
		at := r.At
		r.At = time.Time{}
		return r, at
	})
	kindChanged(&c, "scopes", held.Scopes, g.Scopes, func(r spec.GivenScope) (spec.GivenScope, time.Time) {
		at := r.At
		r.At = time.Time{}
		return r, at
	})
	if len(c.kinds) == 0 {
		return spec.LedgerEntry{}, false
	}
	if c.at.IsZero() {
		c.at = time.Now()
	}
	return spec.LedgerEntry{At: c.at, Action: spec.LedgerGiven, Reason: strings.Join(c.kinds, ", ")}, true
}

// changes are the kinds a put changed, each with its count of rows, and
// the latest time among the rows put of them.
type changes struct {
	kinds []string
	at    time.Time
}

// kindChanged notes in c the kind name where put, not nil, holds other
// rows than held, each row compared by bare: the row without its time,
// and the time.
func kindChanged[R any](c *changes, name string, held, put []R, bare func(R) (R, time.Time)) {
	if put == nil || slices.Equal(rowWords(held, bare), rowWords(put, bare)) {
		return
	}
	for _, r := range put {
		if _, at := bare(r); at.After(c.at) {
			c.at = at
		}
	}
	c.kinds = append(c.kinds, fmt.Sprintf("%s %d", name, len(put)))
}

// rowWords is each of rows without its time as canonical JSON, sorted:
// two lists of the same rows in any order, their JSON values spelled
// another way, give the same words.
func rowWords[R any](rows []R, bare func(R) (R, time.Time)) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		b, _ := bare(r)
		j, err := json.Marshal(b)
		v := jsontext.Value(j)
		if err != nil || v.Canonicalize() != nil {
			out = append(out, fmt.Sprintf("%+v", b))
			continue
		}
		out = append(out, string(v))
	}
	slices.Sort(out)
	return out
}
