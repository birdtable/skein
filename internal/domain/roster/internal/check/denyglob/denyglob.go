// Package denyglob is check's word on a roster's plain Bash deny that puts a
// flag between wildcards, Bash(git commit *--no-verify*) (G-599, #559). Such
// a deny stays the runtime's glob, which reads the whole command line, so a
// commit message that only names the flag is refused as the flag is, and so
// is a commit chained to a command that takes a flag of the same letter:
// git commit * -n * refuses git commit --no-edit; sysctl -n. A [rules]
// entry is matched by skein's gate on the parsed argv, one pattern word to
// one argv word, so it matches the flag itself: check warns, naming the
// glob, and writes it again as a [rules] table to paste in its place.
package denyglob

import (
	"fmt"
	"strconv"
	"strings"
)

// A Deny is one pattern of a plain deny list, at the file and line it is
// written on.
type Deny struct {
	File    string
	Line    int
	Pattern string
}

// A Finding is a deny glob that reads the whole command, at its line, with
// the [rules] table that holds its flag instead.
type Finding struct {
	File    string
	Line    int
	Pattern string
	// Suggestion is a [rules.<key>] table, in skein.toml's syntax.
	Suggestion string
}

// Text is what check says of the glob.
const Text = "this glob reads the whole command line, a commit message and the commands chained after it; a [rules] entry matches the flag itself, on each command"

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: warning: %s: %s:\n%s", f.File, f.Line, f.Pattern, Text, f.Suggestion)
}

// Check is a finding for each deny in denies, in the order given, that is
// a Bash pattern with a flag between wildcards.
func Check(denies []Deny) []Finding {
	var out []Finding
	for _, d := range denies {
		cmd, flag, ok := Shape(d.Pattern)
		if !ok {
			continue
		}
		out = append(out, Finding{File: d.File, Line: d.Line, Pattern: d.Pattern, Suggestion: Suggest(cmd, flag)})
	}
	return out
}

// Shape is the command words and the flag of pattern when it is a Bash
// pattern whose flag has a wildcard before it and one after, in the same
// word or as words of their own: *--no-verify*, * --no-verify*, * -n *. A
// flag with no wildcard before it (git commit -n*) is read where git reads
// it, and a pattern with no flag (git commit *) has none to hold.
func Shape(pattern string) (cmd, flag string, ok bool) {
	body, found := strings.CutPrefix(pattern, "Bash(")
	if !found || !strings.HasSuffix(body, ")") {
		return "", "", false
	}
	words := strings.Fields(strings.TrimSuffix(body, ")"))
	for i, w := range words {
		bare := strings.Trim(w, "*")
		if !strings.HasPrefix(bare, "-") || strings.Trim(bare, "-") == "" {
			continue
		}
		before := strings.HasPrefix(w, "*") || (i > 0 && words[i-1] == "*")
		after := strings.HasSuffix(w, "*") || (i+1 < len(words) && words[i+1] == "*")
		head := cmdOf(words[:i])
		if before && after && len(head) > 0 {
			return strings.Join(head, " "), bare, true
		}
	}
	return "", "", false
}

// cmdOf is the words before the first that holds a wildcard.
func cmdOf(words []string) []string {
	for i, w := range words {
		if strings.Contains(w, "*") {
			return words[:i]
		}
	}
	return words
}

// Suggest is the [rules] table that denies flag on cmd's argv, as the gate
// matches it: a word of its own between wildcards of their own.
func Suggest(cmd, flag string) string {
	key := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, cmd+" "+strings.TrimLeft(flag, "-"))
	pattern := "Bash(" + cmd + " * " + flag + " *)"
	return fmt.Sprintf("[rules.%s]\ndeny = [%s]\nsay = %s\n", key, strconv.Quote(pattern), strconv.Quote("run "+cmd+" without "+flag))
}
