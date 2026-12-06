package gate

// The gate's two readers of what a roster gates: a command rule's pattern and
// an allow_paths glob, beside the Bash matcher that reads the line they
// hold. formation forwards to these until its package goes.

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// gateRule is a gate command in the runtime's permission-rule form: Bash(...),
// the only tool the gate holds.
var gateRule = regexp.MustCompile(`^Bash\(([^()]+)\)$`)

// RulePattern is rule's command pattern, "git push *" for Bash(git push *),
// and false for a rule the gate cannot hold.
func RulePattern(rule string) (string, bool) {
	m := gateRule.FindStringSubmatch(strings.TrimSpace(rule))
	if m == nil || strings.TrimSpace(m[1]) == "" {
		return "", false
	}
	return strings.TrimSpace(m[1]), true
}

// Unread is what the gate holds when the roster can't be read, so it can't
// say which commands are gated: every push, closed. An unread roster
// may name pushes, and a gate that can't run refuses.
var Unread = []string{"git push *"}

// builtIn is the tags the engine gates whatever the roster says: none
// A roster's [rules.irreversible] tags are the only gated set.
var builtIn []string

// Patterns is the command patterns the gate holds: the built-in tags and
// each of rules a pattern can be read from, or Unread when the roster could
// not be read (unread is the error that says why).
func Patterns(rules []string, unread error) []string {
	if unread != nil {
		return slices.Clone(Unread)
	}
	out := slices.Clone(builtIn)
	for _, r := range rules {
		if p, ok := RulePattern(r); ok {
			out = append(out, p)
		}
	}
	return out
}

// MatchPath is whether p, a path relative to the repo, matches pattern,
// where ** is any number of folders and * any part of one name.
func MatchPath(pattern, p string) bool {
	return matchParts(strings.Split(pattern, "/"), strings.Split(p, "/"))
}

func matchParts(pat, parts []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for i := 0; i <= len(parts); i++ {
				if matchParts(pat[1:], parts[i:]) {
					return true
				}
			}
			return false
		}
		if len(parts) == 0 {
			return false
		}
		if ok, err := path.Match(pat[0], parts[0]); err != nil || !ok {
			return false
		}
		pat, parts = pat[1:], parts[1:]
	}
	return len(parts) == 0
}
