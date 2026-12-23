package gate

// The gate's two readers of what a roster gates, a command rule's pattern
// and an allow_paths glob, are kernel/gaterule's, which the roster reads
// too; the gate forwards to them, beside the Bash matcher that reads the
// line they hold.

import (
	"slices"

	"github.com/birdtable/skein/internal/kernel/gaterule"
	"github.com/birdtable/skein/internal/kernel/retired"
)

// RulePattern is rule's command pattern, "git push *" for Bash(git push *),
// and false for a rule the gate cannot hold.
func RulePattern(rule string) (string, bool) { return gaterule.RulePattern(rule) }

// Unread is what the gate holds when the roster can't be read, so it can't
// say which commands are gated: every push, closed. An unread roster
// may name pushes, and a gate that can't run refuses.
var Unread = []string{"git push *"}

// builtIn is the tags the engine gates whatever the roster says: none
// A roster's [rules.irreversible] tags are the only gated set.
var builtIn []string

// Patterns is the command patterns the gate holds: the built-in tags and
// each of rules a pattern can be read from, under a command's 0.6 name too
// where the rule has the one before it, or Unread when the roster could
// not be read (unread is the error that says why).
func Patterns(rules []string, unread error) []string {
	if unread != nil {
		return slices.Clone(Unread)
	}
	out := slices.Clone(builtIn)
	for _, r := range rules {
		if p, ok := RulePattern(r); ok {
			out = append(out, Held(p)...)
		}
	}
	return out
}

// Held is every pattern a deny of pattern holds: itself, and what it says
// under the 0.6 names of the commands it names, as Match reads both.
func Held(pattern string) []string {
	return append([]string{pattern}, retired.DeniedWords(pattern)...)
}

// MatchPath is whether p, a path relative to the repo, matches pattern,
// where ** is any number of folders and * any part of one name.
func MatchPath(pattern, p string) bool { return gaterule.MatchPath(pattern, p) }
