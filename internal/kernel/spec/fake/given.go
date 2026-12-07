package fake

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Given is spec.GivenCopies in memory, for one goroutine at a time. Its
// zero value holds nothing.
type Given struct{ by map[string]spec.Given }

var _ spec.GivenCopies = (*Given)(nil)

// PutGiven replaces project's rows of each kind g holds; machine is only
// checked, as the fake keeps no ledger.
func (f *Given) PutGiven(_ context.Context, project, machine string, g spec.Given) error {
	if err := g.Check(project, machine); err != nil {
		return err
	}
	if f.by == nil {
		f.by = map[string]spec.Given{}
	}
	h := f.by[project]
	h.Config = replaced(h.Config, g.Config, func(r spec.GivenConfig) string { return r.Agent })
	h.Leases = replaced(h.Leases, g.Leases, func(r spec.GivenLease) string { return key(r.ScopeKind, r.Scope) })
	h.Limits = replaced(h.Limits, g.Limits, func(r spec.GivenLimit) string { return r.Name })
	h.Approvals = replaced(h.Approvals, g.Approvals, func(r spec.GivenApproval) string { return r.Decision })
	h.Scopes = replaced(h.Scopes, g.Scopes, func(r spec.GivenScope) string { return key(r.Pattern, r.ExternalID) })
	f.by[project] = h
	return nil
}

// LastGiven is what project holds.
func (f *Given) LastGiven(_ context.Context, project string) (spec.Given, error) {
	return f.by[project], nil
}

// key is a two column key, ordered as its columns are.
func key(a, b string) string { return strings.Join([]string{a, b}, "\x00") }

// replaced is held when given is nil, else given's rows by key, the last
// of a key standing; none is nil.
func replaced[R any](held, given []R, of func(R) string) []R {
	if given == nil {
		return held
	}
	byKey := map[string]R{}
	for _, r := range given {
		byKey[of(r)] = r
	}
	var out []R
	for _, r := range byKey {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b R) int { return cmp.Compare(of(a), of(b)) })
	return out
}
