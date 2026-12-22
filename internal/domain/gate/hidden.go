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
		if expands(w[0]) {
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
	return len(f) >= 2 && Program(f[0]) == gitCmd && f[1] == "push"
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
	}), "push")
}
