package compat

import (
	"fmt"
	"slices"
)

// OTLP is every difference between two versions of the OTLP attribute
// names skein exports, given as plain lists of names (#2763; 13.4). A
// customer's dashboard queries a name as it is written, so a name may be
// added and never renamed or removed: the compare is set containment, each
// old name missing from the new list one breaking change, and each new
// name one additive change. A rename is the old name removed and the new
// one added. The caller hands it each version's names as its mapping
// lists them, the frozen version's and the current one; their order says
// nothing.
//
// A list with an empty name, or a name twice, is refused, naming the side.
func OTLP(old, next []string) (Verdict, error) {
	if err := nameList(old); err != nil {
		return Verdict{}, fmt.Errorf("the old OTLP names: %w", err)
	}
	if err := nameList(next); err != nil {
		return Verdict{}, fmt.Errorf("the new OTLP names: %w", err)
	}
	var w judge
	for _, n := range old {
		if !slices.Contains(next, n) {
			w.add("/names/"+escape(n), Breaking, "removed, so a query of it finds nothing", n, nil)
		}
	}
	for _, n := range next {
		if !slices.Contains(old, n) {
			w.add("/names/"+escape(n), Additive, "added", nil, n)
		}
	}
	return Verdict{Changes: sorted(w.out)}, nil
}

// nameList refuses a list with an empty name or a name twice.
func nameList(names []string) error {
	for i, n := range names {
		if n == "" {
			return fmt.Errorf("name %d is empty", i+1)
		}
		if slices.Contains(names[:i], n) {
			return fmt.Errorf("%s is listed twice", n)
		}
	}
	return nil
}
