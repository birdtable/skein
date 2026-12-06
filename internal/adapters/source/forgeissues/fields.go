package forgeissues

import (
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Pattern is the one pattern this source reads (11.6): named sections in
// an issue's body, a Scope: list of globs, Out of scope:, Acceptance: ids,
// and Questions: as a checklist whose unchecked boxes are open. skein
// defines no template; the team writes its issues to the pattern.
const Pattern = "forge-issues"

// The fields Pattern's issues carry, by the names the [work] fields map,
// and the Questions: section their open count is read from.
const (
	fieldScope      = "scope"
	fieldOut        = "out_of_scope"
	fieldAcceptance = "acceptance"
	fieldQuestions  = "questions_open"
	sectQuestions   = "questions"
)

// Fields is the fields pattern's issues carry, or ErrUnread naming a
// pattern this source does not read.
func (s *Source) Fields(pattern string) ([]spec.FieldSpec, error) {
	if pattern != Pattern {
		return nil, fmt.Errorf("%w: %s reads the %q pattern, not %q", spec.ErrUnread, s.Repo, Pattern, pattern)
	}
	return []spec.FieldSpec{
		{Name: fieldScope, Kind: "globs"},
		{Name: fieldOut, Kind: "globs"},
		{Name: fieldAcceptance, Kind: "ids"},
		{Name: fieldQuestions, Kind: "count"},
	}, nil
}

// Body is what Pattern's sections say of one issue. A body with none of
// them is the zero Body: no section is no field, never an error.
type Body struct {
	Scope         []string // globs the work may touch
	OutOfScope    []string // globs it must not
	Acceptance    []string // acceptance ids, each a line's first word
	QuestionsOpen int      // unchecked boxes under Questions:
}

// section is the field a heading line opens, "" for none of Pattern's,
// and whether line is a heading at all: a Markdown heading, or a plain
// line ending in a colon.
func section(line string) (string, bool) {
	t := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
	head, ok := strings.CutSuffix(t, ":")
	if !ok && !strings.HasPrefix(strings.TrimSpace(line), "#") {
		return "", false // a plain line that ends in no colon is no heading
	}
	switch strings.ToLower(head) {
	case fieldScope:
		return fieldScope, true
	case "out of scope":
		return fieldOut, true
	case fieldAcceptance:
		return fieldAcceptance, true
	case sectQuestions:
		return sectQuestions, true
	}
	return "", true // another heading closes the section before it
}

// ReadBody maps Pattern's sections out of an issue's body. A section runs
// from its heading to the next heading; its entries are list lines, and
// a value in backticks is read without them.
func ReadBody(body string) Body {
	var b Body
	in := ""
	for line := range strings.SplitSeq(body, "\n") {
		item, isItem := listItem(line)
		if !isItem {
			if f, ok := section(line); ok {
				in = f
			}
			continue
		}
		switch in {
		case fieldScope:
			b.Scope = append(b.Scope, value(item))
		case fieldOut:
			b.OutOfScope = append(b.OutOfScope, value(item))
		case fieldAcceptance:
			if w := strings.Fields(value(item)); len(w) > 0 {
				b.Acceptance = append(b.Acceptance, strings.TrimSuffix(w[0], ":"))
			}
		case sectQuestions:
			if strings.HasPrefix(item, "[ ]") {
				b.QuestionsOpen++
			}
		}
	}
	return b
}

// listItem is a list line's text after its marker.
func listItem(line string) (string, bool) {
	t := strings.TrimSpace(line)
	for _, m := range []string{"- ", "* "} {
		if rest, ok := strings.CutPrefix(t, m); ok && strings.TrimSpace(rest) != "" {
			return strings.TrimSpace(rest), true
		}
	}
	return "", false
}

// value is an entry without its backticks.
func value(item string) string { return strings.TrimSpace(strings.ReplaceAll(item, "`", "")) }
