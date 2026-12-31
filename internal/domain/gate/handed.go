package gate

// The commands a command runs because it is given them: a skein job's, xargs' and find's.

import (
	"cmp"
	"slices"
	"strings"
)

// FromInput stands in a command for the words xargs reads, which the line does not say.
const FromInput = "$(xargs)"

// handed are the commands words give their program to run, and whether they run as they are
// written, which xargs' and find's, given words of their own, do not.
func handed(words []string) (argvs [][]string, asWritten bool) {
	if argv := jobArgv(words); len(argv) > 0 {
		return [][]string{argv}, true
	}
	if len(words) == 0 {
		return nil, false
	}
	switch Program(words[0]) {
	case "xargs", "gxargs":
		if argv := xargsArgv(words[1:]); len(argv) > 0 {
			return [][]string{argv}, false
		}
	case "find", "gfind":
		return findArgvs(words[1:]), false
	}
	return nil, false
}

// xargsArgv is the command xargs runs, given its arguments, with FromInput where the words it
// reads go.
func xargsArgv(args []string) []string {
	at, replaced := xargsOptions(args)
	if at >= len(args) {
		return nil
	}
	argv := slices.Clone(args[at:])
	if replaced == "" {
		return append(argv, FromInput)
	}
	for i := range argv {
		argv[i] = strings.ReplaceAll(argv[i], replaced, FromInput)
	}
	return argv
}

// xargsOptions is where the command starts in xargs' arguments, and the text the words read stand
// in for, "" for none. The options are GNU's and the BSDs'.
func xargsOptions(args []string) (at int, replaced string) {
	for ; at < len(args) && len(args[at]) > 1 && args[at][0] == '-'; at++ {
		if args[at] == "--" {
			return at + 1, replaced
		}
		read := xargsShort
		if strings.HasPrefix(args[at], "--") {
			read = xargsLong
		}
		text, took := read(args[at], args[at+1:])
		replaced = cmp.Or(text, replaced)
		if took {
			at++
		}
	}
	return at, replaced
}

// xargsLong reads a, a long option of xargs: the text it replaces, "" for none, and whether its
// value is the next word.
func xargsLong(a string, _ []string) (replaced string, took bool) {
	name, value, joined := strings.Cut(a, "=")
	switch name {
	case "--replace":
		return cmp.Or(value, "{}"), false
	case "--arg-file", "--delimiter", "--max-args", "--max-procs", "--max-chars", "--process-slot-var":
		return "", !joined
	}
	return "", false
}

// xargsShort is xargsLong for a word of short options, rest the words after it.
func xargsShort(a string, rest []string) (replaced string, took bool) {
	at := strings.IndexAny(a, "adEIJLnPRSsi")
	if at < 0 {
		return "", false
	}
	value := a[at+1:]
	if a[at] == 'i' {
		return cmp.Or(value, "{}"), false
	}
	if value == "" && len(rest) > 0 {
		value, took = rest[0], true
	}
	if a[at] == 'I' || a[at] == 'J' {
		return value, took
	}
	return "", took
}

// findArgvs are the commands find runs, given its arguments.
func findArgvs(args []string) (out [][]string) {
	for i := 0; i < len(args); i++ {
		if !slices.Contains([]string{"-exec", "-execdir", "-ok", "-okdir"}, args[i]) {
			continue
		}
		end := i + 1
		for end < len(args) && args[end] != ";" && (args[end] != "+" || args[end-1] != "{}") {
			end++
		}
		if end > i+1 {
			out = append(out, args[i+1:end])
		}
		i = end
	}
	return out
}

// MovesGit is whether words, a find, may run git in the folder of each thing found.
func MovesGit(words []string) bool {
	if len(words) == 0 || !slices.Contains([]string{"find", "gfind"}, Program(words[0])) ||
		!slices.Contains(words, "-execdir") && !slices.Contains(words, "-okdir") {
		return false
	}
	return slices.ContainsFunc(words[1:], func(w string) bool {
		return runsGit(w) || strings.Contains(w, "$") || slices.Contains(Shells(), Program(w))
	})
}
