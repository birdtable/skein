// Package rules is check's word on a roster's [rules.<key>] tables, each
// handed in as a value facts/roster/read read (#402). A rule
// that denies nothing, a key two rules share in one file, a mode that is
// neither closed nor open and a misspelt name of a rule skein knows are
// refused: rules.* is a security class, and a gate key ignored in silence
// is an R9 failure. A deny without its say is a warning naming the rule,
// since every refusal should say what to do instead.
package rules

import (
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/keyclass"
	"github.com/birdtable/skein/internal/kernel/nearest"
)

// The modes a rule fails in, as facts/roster/read reads them.
const (
	ModeClosed = "closed"
	ModeOpen   = "open"
)

// Known are the rules skein gives a meaning to by name: the irreversible
// tags and the protected paths. Any other key is a team's own rule, unless
// it is a near miss of one of these.
func Known() []string { return []string{"irreversible", "protected_paths"} }

// Security are the security-class keys: an unknown key under one of them
// is refused, and any other unknown key is warned (plan, section 8 item
// 23). The list is nearest's, which the roster, machine.toml and config
// files are read by, so check and the loaders hold one list (#1780).
func Security() []string { return keyclass.Security() }

// A Severity is whether a finding stops check or only tells.
type Severity int

const (
	// Warn is told, and check passes.
	Warn Severity = iota
	// Refuse fails check.
	Refuse
)

func (s Severity) String() string {
	if s == Refuse {
		return "refused"
	}
	return "warning"
}

// UnknownKey is how check takes a key it does not know under top, the
// first part of its dotted name: refused in a security class, else warned.
func UnknownKey(top string) Severity {
	if keyclass.Refused([]string{top}, "") {
		return Refuse
	}
	return Warn
}

// A Rule is one [rules.<key>] as read: its key, the file and line of its
// header, its deny patterns, its say and its mode ("" when the file left
// it out, which is closed).
type Rule struct {
	Key, File string
	Line      int
	Deny      []string
	Say, Mode string
}

// A Finding is one thing check says about a rule, at its line.
type Finding struct {
	Severity  Severity
	Key, File string
	Line      int
	Text      string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: %s: %s", f.File, f.Line, f.Severity, f.Text)
}

// Check is every finding on rules, in the order given, each rule's in a
// fixed order: its name, a key a rule before it in the same file holds,
// its patterns, its mode and its say.
func Check(rules []Rule) []Finding {
	var out []Finding
	seen := map[string]int{}
	for _, r := range rules {
		add := func(s Severity, format string, args ...any) {
			out = append(out, Finding{Severity: s, Key: r.Key, File: r.File, Line: r.Line, Text: fmt.Sprintf(format, args...)})
		}
		if !slices.Contains(Known(), r.Key) {
			if near := nearest.Name(r.Key, Known()); near != "" {
				add(UnknownKey("rules"), "rules.%s is no rule skein knows. Did you mean rules.%s?", r.Key, near)
			}
		}
		id := r.File + "\x00" + r.Key
		if first, ok := seen[id]; ok {
			add(Refuse, "rules.%s is written twice in %s, first at line %d: one table per rule", r.Key, r.File, first)
		} else {
			seen[id] = r.Line
		}
		if len(r.Deny) == 0 {
			add(Refuse, "rules.%s denies nothing: give it deny = [\"Bash(...)\"], the patterns it holds", r.Key)
		}
		if r.Mode != "" && r.Mode != ModeClosed && r.Mode != ModeOpen {
			add(Refuse, "rules.%s.mode: %q is not a mode: it is %s or %s", r.Key, r.Mode, ModeClosed, ModeOpen)
		}
		if len(r.Deny) != 0 && strings.TrimSpace(r.Say) == "" {
			add(Warn, "rules.%s has no say: a refusal by it names the rule and %s, and not what to do instead", r.Key, strings.Join(r.Deny, ", "))
		}
	}
	return out
}

// Refused is whether any of finds stops check.
func Refused(finds []Finding) bool {
	return slices.ContainsFunc(finds, func(f Finding) bool { return f.Severity == Refuse })
}
