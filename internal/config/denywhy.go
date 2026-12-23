package config

import (
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/retired"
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
	// Written is the rule as the file has it, where Rule is the same deny
	// under a command's 0.6 name (holdRenamed), "" where Rule is written.
	Written string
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

// holdRenamed adds to e's denies what each says under the 0.6 names of the
// commands it names, beside the rule as it is written: a rename takes no deny
// away. The allow rules gain nothing, since a right is only ever written.
func (e *Effective) holdRenamed() {
	written := slices.Clone(e.Denies)
	rules := make([]string, len(written))
	for i, d := range written {
		rules[i] = d.Rule
	}
	missing := retired.Missing(rules)
	for i, d := range written {
		for _, now := range missing[i] {
			if slices.Contains(e.Deny, now) {
				continue
			}
			e.Deny = append(e.Deny, now)
			e.Denies = append(e.Denies, DenyRule{Rule: now, Why: d.Why, File: d.File, Line: d.Line, Written: d.Rule})
		}
	}
	slices.Sort(e.Deny)
}

// RenamedDenies is a warning for each deny rule, in any file of the tree,
// that names a command by a name 0.6 retires, at the line of its list: what
// it holds now that its file does not deny yet, and whether to write that in
// its place or beside it. A rule without skein's name in it, as
// "Bash(*; prune *)", names nothing 0.6 renamed: what its * lets stand there
// is held, and nothing is said of it.
func (t *Tree) RenamedDenies() []Warning {
	var out []Warning
	all, written := t.plainDenies(), map[string][]string{}
	for _, d := range all {
		written[d.File] = append(written[d.File], d.Pattern)
	}
	missing := map[string][][]string{}
	for file, rules := range written {
		missing[file] = retired.Missing(rules)
	}
	for _, d := range all {
		now := missing[d.File][0] // in the order its file has them
		missing[d.File] = missing[d.File][1:]
		if len(now) == 0 || !strings.Contains(strings.ToLower(d.Pattern), names.Tool) {
			continue
		}
		write := "write that in its place"
		if !retired.Replaces(d.Pattern, retired.Denied(d.Pattern)) {
			write = "write that beside it, since it holds more than that"
		}
		w := Warning{File: d.File, Line: d.Line, Msg: "deny " + d.Pattern + " names what 0.6 renamed, so skein also denies " + strings.Join(now, ", ") + ": " + write}
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}
