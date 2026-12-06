package read

// A rule is [rules.<key>]: the tool patterns it denies,
// in the runtime's permission-rule form, what to do instead, an optional
// condition and whether it fails closed or open. A roster's plain deny lists and [gate]
// commands carry no name, so a refusal cannot say which rule made it nor a
// cost be put to one; a rule names itself, and carries the line it was
// written on, so the refusal can say both. It is read at
// project, kind and agent level, each file on its own; how the levels add
// up is the merge's, not this reader's. when is carried as written: its
// expression is read where it is evaluated.

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// The keys of a rule.
const (
	KeyDeny = "deny"
	KeySay  = "say"
	KeyWhen = "when"
	KeyMode = "mode"
)

// RuleKeys are the keys a rule may hold; any other is a finding.
var RuleKeys = []string{KeyDeny, KeySay, KeyWhen, KeyMode}

// The modes a rule fails in: closed holds the call when the rule cannot be
// decided, open lets it through and records why.
const (
	ModeClosed = "closed"
	ModeOpen   = "open"
)

// The config levels beside Project a rule is read at: a kind's file,
// kinds/<kind>.toml, and an agent's, agents/<name>.toml.
const (
	Kind  = "kind"
	Agent = "agent"
)

// RuleLevels are the levels rules are read at, broadest first.
var RuleLevels = []string{Project, Kind, Agent}

// A Rule is one [rules.<key>] table. Mode is ModeClosed unless the table
// says open. Sources holds a key's source for each key the table sets.
type Rule struct {
	Key string
	// At is the table's own header.
	At Source
	// Deny are the tool patterns the rule denies, Bash(git push --force *).
	Deny []string
	// Say is what to do instead, told with the refusal.
	Say string
	// When is the condition the rule holds under, "" for always.
	When    string
	Mode    string
	Sources map[string]Source
}

// toolRule is a pattern in the runtime's permission-rule form: a tool's name,
// with what it applies to in brackets or alone for every call of it.
var toolRule = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*(\(.+\))?$`)

// Rules reads every [rules.<key>] of src, a file at level shown as show, in
// the order the file writes them. A level that is not one of RuleLevels and
// a file TOML cannot parse are errors; a key that is not a rule's, a value
// of the wrong shape and a rule that denies nothing are findings, and a
// rule with no deny it can hold is left out, never read as one that holds
// nothing quietly. A finding's Key is the rule's key, dotted with the key
// of the rule it is about.
func Rules(level, show string, src []byte) ([]Rule, []Finding, error) {
	if !slices.Contains(RuleLevels, level) {
		return nil, nil, fmt.Errorf("%s: rules are read at %s level, not %q", show, strings.Join(RuleLevels, ", "), level)
	}
	m, err := Tree(show, src)
	if err != nil {
		return nil, nil, err
	}
	lines := keyLines(src)
	at := func(path string) Source { return Source{Level: level, File: show, Line: lineOf(lines, path)} }
	raw, ok := m["rules"]
	if !ok {
		return nil, nil, nil
	}
	tables, ok := raw.(map[string]any)
	if !ok {
		return nil, []Finding{{At: at("rules"), Key: "rules", Text: "rules is a table of [rules.<key>], one per rule"}}, nil
	}
	var out []Rule
	var finds []Finding
	for key, v := range tables {
		if key == KeyProtectedPaths || key == KeyIrreversible || key == KeyRedact {
			continue // not a rule: Protected, Irreversible and Redact read them
		}
		path := "rules." + key
		t, ok := v.(map[string]any)
		if !ok {
			finds = append(finds, Finding{At: at(path), Key: key, Text: fmt.Sprintf("rules.%s is a table: [rules.%s]", key, key)})
			continue
		}
		r := Rule{Key: key, At: at(path), Mode: ModeClosed, Sources: map[string]Source{}}
		for k, val := range t {
			src := at(path + "." + k)
			if why := r.set(k, val); why != "" {
				finds = append(finds, Finding{At: src, Key: key + "." + k, Text: fmt.Sprintf("rules.%s.%s: %s", key, k, why)})
				continue
			}
			r.Sources[k] = src
		}
		if len(r.Deny) == 0 {
			finds = append(finds, Finding{At: r.At, Key: key + "." + KeyDeny, Text: fmt.Sprintf("rules.%s denies nothing: give it deny = [\"Bash(...)\"], the patterns it holds", key)})
			continue
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b Rule) int { return a.At.Line - b.At.Line })
	slices.SortFunc(finds, func(a, b Finding) int { return a.At.Line - b.At.Line })
	return out, finds, nil
}

// set takes v as the rule's key k, and says why when it can't.
func (r *Rule) set(k string, v any) string {
	switch k {
	case KeyDeny:
		if why := strs(v, &r.Deny, "tool patterns, such as \"Bash(git push --force *)\""); why != "" {
			return why
		}
		for _, p := range r.Deny {
			if !toolRule.MatchString(p) {
				r.Deny = nil
				return fmt.Sprintf("%q is no tool pattern: write the tool and what it applies to, such as \"Bash(git push --force *)\"", p)
			}
		}
	case KeySay, KeyWhen:
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return "words in quotes"
		}
		if k == KeySay {
			r.Say = s
		} else {
			r.When = s
		}
	case KeyMode:
		s, _ := v.(string)
		if s != ModeClosed && s != ModeOpen {
			return fmt.Sprintf("%q or %q", ModeClosed, ModeOpen)
		}
		r.Mode = s
	default:
		why := fmt.Sprintf("a rule holds no key %s; its keys are %s", k, strings.Join(RuleKeys, ", "))
		if near := nearest.Name(k, RuleKeys); near != "" {
			why += fmt.Sprintf(". Did you mean %s?", near)
		}
		return why
	}
	return ""
}
