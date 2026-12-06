// Package compat judges a change to skein's public schema: for an old and a
// new version of one artifact it lists each difference, where it is, and
// whether a reader or a document of the old version breaks on it. The
// freeze reads it to say whether a change needs a major version (7.4). It
// imports the standard library alone, as the rest of the schema tree does.
package compat

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// A Class is what a difference costs whoever holds the old version.
type Class string

const (
	// Breaking is a difference that fails a document valid under the old
	// version, takes away what a reader of it reads, or grows a closed list
	// it switches on.
	Breaking Class = "breaking"
	// Additive is a difference that only widens: what was valid stays
	// valid, and what was read is still there.
	Additive Class = "additive"
)

// A Change is one difference between the two versions.
type Change struct {
	// Pointer is where it is in the document, as RFC 6901 writes it:
	// /properties/agent/type.
	Pointer string
	Class   Class
	// Kind says what changed, in a word or two: removed, retyped, required,
	// tightened, enum value removed.
	Kind string
	// Old and New are the values on either side as JSON, "" where a side
	// has none.
	Old, New string
}

// String is the change as one line: its class, pointer, kind and values.
func (c Change) String() string {
	s := fmt.Sprintf("%s %s: %s", c.Class, c.Pointer, c.Kind)
	if c.Old != "" || c.New != "" {
		s += fmt.Sprintf(" (%s -> %s)", or(c.Old, "none"), or(c.New, "none"))
	}
	return s
}

// A Verdict is every difference between two versions, in pointer order.
type Verdict struct {
	Changes []Change
}

// Breaking is whether any change breaks the old version's holders.
func (v Verdict) Breaking() bool {
	return slices.ContainsFunc(v.Changes, func(c Change) bool { return c.Class == Breaking })
}

// Of is the changes of class c, in pointer order.
func (v Verdict) Of(c Class) []Change {
	var out []Change
	for _, ch := range v.Changes {
		if ch.Class == c {
			out = append(out, ch)
		}
	}
	return out
}

// String is each change on a line of its own, "no change" for none.
func (v Verdict) String() string {
	if len(v.Changes) == 0 {
		return "no change"
	}
	lines := make([]string, len(v.Changes))
	for i, c := range v.Changes {
		lines[i] = c.String()
	}
	return strings.Join(lines, "\n")
}

// sorted puts changes in pointer order, then by kind, so two runs over the
// same documents say the same.
func sorted(cs []Change) []Change {
	slices.SortStableFunc(cs, func(a, b Change) int {
		return cmp.Or(strings.Compare(a.Pointer, b.Pointer), strings.Compare(a.Kind, b.Kind))
	})
	return cs
}

func or(s, dflt string) string {
	if s == "" {
		return dflt
	}
	return s
}
