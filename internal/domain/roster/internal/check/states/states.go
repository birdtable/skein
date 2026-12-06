// Package states is check's word on a roster's [states.<name>] tables, each
// handed in as a value facts/roster/read read, beside the names the roster
// declares (G-003). A role no kind or agent declares, a repo
// the roster does not hold, an ask name that is no agent, kind or role, and
// a state named twice are refused with the nearest name: a state that
// names what nothing declares lets nobody start, push or ask while check
// says it does, an R9 failure. An unattended state whose ask is "*" is a
// warning, since the ask guard then holds nobody's question back.
package states

import (
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// Any is the word a list uses for every name.
const Any = "*"

// The keys a finding is at, as the state's table writes them.
const (
	KeyRoles = "roles"
	KeyRepos = "repos"
	KeyAsk   = "ask"
)

// A State is one [states.<name>] as read: its name, the file and line of
// its header, its lists and whether it runs unattended. Lines holds the
// line of each key the table sets; a key it leaves out is at the header.
type State struct {
	Name, File        string
	Line              int
	Roles, Repos, Ask []string
	Unattended        bool
	Lines             map[string]int
}

// Declared is what the roster names that a state may refer to: its roles
// and kinds, its agents and its repos (owner/name).
type Declared struct {
	Roles, Agents, Repos []string
}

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

// A Finding is one thing check says about a state, at its line.
type Finding struct {
	Severity         Severity
	State, Key, File string
	Line             int
	Text             string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: %s: %s", f.File, f.Line, f.Severity, f.Text)
}

// Check is every finding on states against d, in the order given, each
// state's in a fixed order: its name, its roles, its repos, its ask list.
func Check(states []State, d Declared) []Finding {
	var out []Finding
	seen := map[string]int{}
	askable := slices.Concat(d.Agents, d.Roles)
	for _, s := range states {
		at := func(key string) int {
			if l, ok := s.Lines[key]; ok {
				return l
			}
			return s.Line
		}
		add := func(sev Severity, key, format string, args ...any) {
			out = append(out, Finding{Severity: sev, State: s.Name, Key: key, File: s.File, Line: at(key), Text: fmt.Sprintf(format, args...)})
		}
		if first, ok := seen[s.Name]; ok {
			add(Refuse, "", "states.%s is written twice, first at line %d: one table per state", s.Name, first)
		} else {
			seen[s.Name] = s.Line
		}
		for _, r := range unknown(s.Roles, d.Roles) {
			add(Refuse, KeyRoles, "states.%s.roles: %q is no role or kind the roster declares%s", s.Name, r, didYouMean(r, d.Roles))
		}
		for _, r := range unknown(s.Repos, d.Repos) {
			add(Refuse, KeyRepos, "states.%s.repos: %q is no repo the roster holds%s", s.Name, r, didYouMean(r, d.Repos))
		}
		for _, a := range unknown(s.Ask, askable) {
			add(Refuse, KeyAsk, "states.%s.ask: %q is no agent, kind or role the roster declares%s", s.Name, a, didYouMean(a, askable))
		}
		if s.Unattended && slices.Contains(s.Ask, Any) {
			add(Warn, KeyAsk, "states.%s.ask is %q in an unattended state: every agent may still ask a person, so the ask guard holds no question back", s.Name, Any)
		}
	}
	return out
}

// unknown is each of list that is neither Any nor one of known, in order.
func unknown(list, known []string) []string {
	var out []string
	for _, v := range list {
		if v != Any && !slices.Contains(known, v) {
			out = append(out, v)
		}
	}
	return out
}

// didYouMean is the nearest of known to v as a sentence's end, or "".
func didYouMean(v string, known []string) string {
	if near := nearest.Name(v, known); near != "" {
		return fmt.Sprintf(". Did you mean %s?", near)
	}
	return ""
}

// Refused is whether any of finds stops check.
func Refused(finds []Finding) bool {
	return slices.ContainsFunc(finds, func(f Finding) bool { return f.Severity == Refuse })
}

// Lines is the findings one to a line, for check's report.
func Lines(finds []Finding) string {
	parts := make([]string, len(finds))
	for i, f := range finds {
		parts[i] = f.String()
	}
	return strings.Join(parts, "\n")
}
