// Package gaterule reads what a roster gates, below both the roster and
// the gate: a command rule's pattern and an allow_paths glob. The roster
// checks them as it is read, and the gate holds them as a line runs; both
// import this, and neither imports the other.
package gaterule

import (
	"path"
	"strings"
)

// RulePattern is rule's command pattern, "git push *" for Bash(git push *),
// and false for a rule the gate cannot hold: Bash(...), the runtime's form of
// a command rule, is the only tool it holds, with no parenthesis inside. It is
// read for every rule of an agent at every call, so by hand and not by a
// regular expression.
func RulePattern(rule string) (string, bool) {
	inside, opens := strings.CutPrefix(strings.TrimSpace(rule), "Bash(")
	inside, closes := strings.CutSuffix(inside, ")")
	inside, bare := strings.TrimSpace(inside), !strings.ContainsAny(inside, "()")
	if !opens || !closes || !bare || inside == "" {
		return "", false
	}
	return inside, true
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
