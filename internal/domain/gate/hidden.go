package gate

import (
	"regexp"
	"slices"
	"strings"
)

// Hidden is the program word of the first command of line that may push and
// that no pattern can be matched against: its program, or what a shell is
// given before its script, is a word the shell expands. "" for none, where
// patterns gate no push, and for a line that can't be read, which Gated
// holds itself.
func Hidden(patterns []string, line string) string {
	if !slices.ContainsFunc(patterns, gatesPush) {
		return ""
	}
	cmds, err := Read(line)
	if err != nil {
		return ""
	}
	for _, c := range cmds {
		w := c.Words
		if len(w) == 0 || !slices.ContainsFunc(w, saysPush) {
			continue
		}
		if expands(w[0]) && pushes(w) {
			return w[0]
		}
		if !c.Literal {
			if a := hiddenFromShell(w); a != "" {
				return a
			}
		}
	}
	return ""
}

// pushes is whether w, the words of a program the shell expands, may be a push:
// its name says so, a word is push and not stash's, or a word is a script that
// says so, one given by -c or one that runs git. Prose that only says push is
// none.
func pushes(w []string) bool {
	if saysPush(w[0]) {
		return true
	}
	for i := 1; i < len(w); i++ {
		switch {
		case w[i] == pushCmd:
			if w[i-1] != "stash" {
				return true
			}
		case !saysPush(w[i]):
		case scriptFlag.MatchString(w[i-1]) || runsGit(w[i]):
			return true
		}
	}
	return false
}

// scriptFlag is the option that gives a shell its script, joined to others or not.
var scriptFlag = regexp.MustCompile(`^-[A-Za-z]*c$`)

// runsGit is whether a word of script is the program git.
func runsGit(script string) bool {
	return slices.ContainsFunc(strings.Fields(script), func(f string) bool { return Program(f) == gitCmd })
}

// hiddenFromShell is the first word the shell expands of those a shell, the program of w, is given
// up to its script or file, "" for none.
func hiddenFromShell(w []string) string {
	name, args := Shell(w)
	if name == "" {
		return ""
	}
	for _, a := range args {
		if expands(a) {
			return a
		}
		if !strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "+") {
			break
		}
	}
	return ""
}

// gatesPush is whether pattern is one of a git push.
func gatesPush(pattern string) bool {
	f := strings.Fields(pattern)
	return len(f) >= 2 && Program(f[0]) == gitCmd && f[1] == pushCmd
}

// plainTail is a path whose last part is a name as written.
var plainTail = regexp.MustCompile(`[/\\][A-Za-z0-9_.+-]+$`)

// expands is whether the program word names is one the shell works out: it
// holds an expansion or a glob, and does not end in a written name, as
// "$DIR/tool" does. [ and [[ are the test commands.
func expands(word string) bool {
	return word != "[" && word != "[[" && strings.ContainsAny(word, "$`*?[{") && !plainTail.MatchString(word)
}

// saysPush is whether push is a word of word, or of the script it holds.
func saysPush(word string) bool {
	return slices.Contains(strings.FieldsFunc(word, func(r rune) bool {
		return strings.ContainsRune(" \t\n;&|()<>'\"`", r)
	}), pushCmd)
}
