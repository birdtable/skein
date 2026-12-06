// Package redact is the redactor over a set of rules: the shipped ones and
// a project's patterns, which the roster holds as data (R7). The shipped
// rules and the scan stay in the kernel.
package redact

import (
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/birdtable/go-run/redact/shape"

	kredact "github.com/birdtable/skein/internal/kernel/redact"
)

// A Pattern is one rule a project adds to the shipped ones, as data its
// roster holds: the engine names no project (R7), so nothing here knows a
// project's patterns, only how to take them in. Keep is the group whose
// text stays, as shape.Rule's, 0 for none.
type Pattern struct {
	ID   string
	Expr string
	Keep int
}

// A Set is the shipped rules (Shipped) and a project's
// patterns after them, each with an id, built once per process from the
// roster. It is read only.
type Set struct {
	rules    []shape.Rule
	replacer shape.Rules
}

// NewSet is the shipped rules and then project's patterns, in order, so a
// token of a shipped shape keeps its shipped id. It refuses a pattern with
// no id, one whose id is taken (a shipped rule's or an earlier pattern's),
// and one that does not compile or whose Keep names a group it lacks.
func NewSet(project ...Pattern) (Set, error) {
	rules := Shipped()
	seen := map[string]bool{}
	for _, r := range rules {
		seen[r.ID] = true
	}
	for _, p := range project {
		re, err := regexp.Compile(p.Expr)
		switch {
		case p.ID == "":
			return Set{}, errors.New("a redaction pattern has no id")
		case seen[p.ID]:
			return Set{}, fmt.Errorf("the redaction pattern id %q is already taken", p.ID)
		case err != nil:
			return Set{}, fmt.Errorf("the redaction pattern %q does not compile: %w", p.ID, err)
		case p.Keep < 0 || p.Keep > re.NumSubexp():
			return Set{}, fmt.Errorf("the redaction pattern %q keeps group %d, which it lacks", p.ID, p.Keep)
		}
		seen[p.ID] = true
		rules = append(rules, shape.Rule{ID: p.ID, Pattern: re, Keep: p.Keep})
	}
	r, err := shape.New(rules...)
	if err != nil {
		return Set{}, err
	}
	return Set{rules: rules, replacer: r}, nil
}

// String is text with every stretch of a rule's shape taken out, as
// Shapes().String does for the shipped rules.
func (s Set) String(text string) string { return s.replacer.String(text) }

// Apply is text with every stretch taken out, and the ids of the rules that
// fired, each once, in the order of their first stretch in the text. It
// returns the id and never the text it matched, so a caller that only
// records that a secret was there never carries it.
func (s Set) Apply(text string) (string, []string) {
	var ids []string
	for _, h := range kredact.ScanRules(s.rules, text) {
		if !slices.Contains(ids, h.Rule) {
			ids = append(ids, h.Rule)
		}
	}
	return s.replacer.String(text), ids
}
