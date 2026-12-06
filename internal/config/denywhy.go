package config

import (
	"slices"
	"strings"
)

// A deny entry is a rule alone, "Bash(npm publish *)", or a rule and why
// it holds: { rule = "...", why = "what to do instead" }. The launch
// list takes the rules; the hook's refusal says the why, which the runtime's own
// refusal of a launch-time rule does not.

// denyKey is the key those entries are written under.
const denyKey = "deny"

// A DenyRule is one of an agent's deny rules and where it is written: the
// first level that writes it, general first, and the narrowest why.
type DenyRule struct {
	Rule, Why, File string
	Line            int
}

// denyEntries is v, a deny list, as its rules alone and each rule's why,
// and what is wrong with it, "" when nothing is. A value that is no list is
// returned as it came, for the list's own reader to refuse.
func denyEntries(v any) (any, map[string]string, string) {
	var arr []any
	switch l := v.(type) {
	case []any:
		arr = l
	case []map[string]any:
		for _, t := range l {
			arr = append(arr, t)
		}
	default:
		return v, nil, ""
	}
	out := make([]any, 0, len(arr))
	var whys map[string]string
	for _, e := range arr {
		t, ok := e.(map[string]any)
		if !ok {
			out = append(out, e)
			continue
		}
		rule, isRule := t["rule"].(string)
		why, isWhy := t["why"].(string)
		if !isRule || !isWhy || rule == "" || strings.TrimSpace(why) == "" || strings.ContainsAny(why, "\n\r") || len(t) != 2 {
			return nil, nil, `holds a table that is not { rule = "Bash(...)", why = "one line" }`
		}
		if whys == nil {
			whys = map[string]string{}
		}
		whys[rule] = why
		out = append(out, rule)
	}
	return out, whys, ""
}

// denyRules is every rule the levels deny, general first.
func denyRules(ls []layer) []DenyRule {
	var out []DenyRule
	for _, l := range ls {
		v, set := l[denyKey]
		if !set {
			continue
		}
		rules, ok := v.v.([]string)
		if !ok {
			continue
		}
		for _, r := range rules {
			i := slices.IndexFunc(out, func(d DenyRule) bool { return d.Rule == r })
			if i < 0 {
				i, out = len(out), append(out, DenyRule{Rule: r, File: v.file, Line: v.line})
			}
			if why := v.why[r]; why != "" {
				out[i].Why = why
			}
		}
	}
	return out
}
