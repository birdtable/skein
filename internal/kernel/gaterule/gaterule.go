// Package gaterule reads what a roster gates, below both the roster and
// the gate: a command rule's pattern and an allow_paths glob. The roster
// checks them as it is read, and the gate holds them as a line runs; both
// import this, and neither imports the other.
package gaterule

import (
	"path"
	"regexp"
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
