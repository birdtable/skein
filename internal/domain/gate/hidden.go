package gate

import (
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/go-shell/shell/bash"
)

// Hidden is the word of the first command of line that may push and that no
// pattern can be matched against: its program, git's subcommand, or what a
// shell is given before its script, is a word the shell expands. "" for none,
// where patterns gate no push, and for a line that can't be read, which Gated
// holds itself. A subcommand in a variable is Valued's.
func Hidden(patterns []string, line string) string {
	if !slices.ContainsFunc(patterns, gatesPush) {
		return ""
	}
	said, err := Said(line)
	if err != nil {
		return ""
	}
	for _, c := range said.Commands {
		w := c.Words
		switch {
		case len(w) == 0:
		case w[0] == FromInput && listsPush(line), MayPush(w) && !elsewhere(said, w):
			return w[0]
		case Program(w[0]) == gitCmd:
			if sub := hiddenSubcommand(w); sub != "" && !ref.MatchString(sub) && mayBePush(sub, line, said.Commands) {
				return sub
			}
		case !c.Literal && slices.ContainsFunc(w, saysPush):
			if a := hiddenFromShell(w); a != "" {
				return a
			}
		}
	}
	return ""
}

// MayPush is whether words run a program the shell expands and may be a push.
func MayPush(words []string) bool { return len(words) > 0 && expands(words[0]) && pushes(words) }

// hiddenSubcommand is git's subcommand in w, a git command, where it is a word
// the shell expands, "" where it is not.
func hiddenSubcommand(w []string) string {
	if w = Words(w); len(w) > 1 && expands(w[1]) {
		return w[1]
	}
	return ""
}

// mayBePush is whether sub, a subcommand the shell expands, may be push: a list
// of names is when it holds it, and what a function or a script is given when
// line says push outside its prose.
func mayBePush(sub, line string, cmds []bash.Command) bool {
	switch {
	case nameList.MatchString(sub):
		return listsPush(sub)
	case positional.MatchString(sub):
		return listsPush(withoutProse(line, cmds))
	}
	return true
}

// withoutProse is line without the words of cmds, its commands, that hold a
// space: a message or the like. The script a shell is given is read as
// commands of its own, so it is no word and stays.
func withoutProse(line string, cmds []bash.Command) string {
	for _, c := range cmds {
		for i, w := range c.Words {
			if i > 0 && strings.ContainsAny(w, " \t\n") {
				line = strings.ReplaceAll(line, w, "")
			}
		}
	}
	return line
}

// nameList is a brace list of names as written.
var nameList = regexp.MustCompile(`^\{[A-Za-z0-9_./=-]*(?:,[A-Za-z0-9_./=-]*)+\}$`)

// positional is a word that is what a function or a script is given.
var positional = regexp.MustCompile(`^\$(?:[0-9@*]|\{[0-9@*]+[^{}]*\})$`)

// fallback is a word that is ${NAME:-program}, its program a name as written.
var fallback = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*):?-([A-Za-z0-9_./+-]+)\}$`)

// elsewhere is whether the program of w, a command of the line said, is
// ${NAME:-program} and that program, which is neither git nor a shell: the line
// gives NAME no value, and no other word is git or one the shell expands, so
// push is an argument like another.
func elsewhere(said bash.Line, w []string) bool {
	m := fallback.FindStringSubmatch(w[0])
	if m == nil || Program(m[2]) == gitCmd || slices.Contains(Shells(), Program(m[2])) {
		return false
	}
	if slices.ContainsFunc(w[1:], func(a string) bool { return expands(a) || runsGit(a) }) {
		return false
	}
	return !slices.ContainsFunc(said.Assignments, func(a bash.Assign) bool {
		name, known := a.Name.Value()
		return !known || name == m[1]
	})
}

// pushes is whether w, the words of a program the shell expands, may be a push:
// its name says so, a word is push and not stash's, or a word is a script that
// says so. Prose that only says push is none.
func pushes(w []string) bool {
	if listsPush(w[0]) {
		return true
	}
	for i := 1; i < len(w); i++ {
		if w[i] == pushCmd && w[i-1] != "stash" {
			return true
		}
	}
	return scripted(w)
}

// scripted is whether a word of w after its program is a script that says
// push: one given by -c, or one that runs git.
func scripted(w []string) bool {
	for i := 1; i < len(w); i++ {
		if w[i] != pushCmd && saysPush(w[i]) && (scriptFlag.MatchString(w[i-1]) || runsGit(w[i])) {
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
// up to its script or file, "" for none, and where no word is a script that says push: a file's
// arguments are the file's.
func hiddenFromShell(w []string) string {
	name, args := Shell(w)
	if name == "" || !scripted(w) {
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

// blanks are what ends a word of a script, quotes among them.
const blanks = " \t\n;&|()<>'\"`"

// saysPush is whether push is a word of word, or of the script it holds.
func saysPush(word string) bool { return holdsPush(word, blanks) }

// listsPush is saysPush where a brace list or a variable's default may hold it.
func listsPush(word string) bool {
	return holdsPush(opening.ReplaceAllString(word, " "), blanks+"{,}=")
}

// opening is a variable's expansion up to the word it may give instead.
var opening = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*(?::?[-=+?])?`)

func holdsPush(word, ends string) bool {
	return slices.Contains(strings.FieldsFunc(word, func(r rune) bool { return strings.ContainsRune(ends, r) }), pushCmd)
}
