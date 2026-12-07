package jobs

// What the hook matches, and says, for a line it can't read as a shell
// line (gate.Commands): zsh's own syntax, an unended heredoc, a wrapper's
// unknown option.

import (
	"regexp"
	"slices"
	"strings"
)

// heredocStart is a heredoc's operator and its delimiter, with what quotes
// it; <<< is a here-string, which starts none.
var heredocStart = regexp.MustCompile(`(?:^|[^<])<<(-?)[ \t]*([\\"']?)([A-Za-z_][A-Za-z0-9_]*)`)

// shellFed is a line that gives a heredoc to a shell with no script file
// and no -c.
var shellFed = regexp.MustCompile(`(?:^|[;&|(])[ \t]*(?:[^ \t;&|]*/)?(?:sh|bash|zsh|dash|ksh)(?:[ \t]+-[abefhkmnuvxils]+)*[ \t]*<<`)

// withoutHeredocs is line without the bodies of its heredocs: they are
// data, never a command of the line. A body stays where its delimiter is
// unquoted and it holds a $( or a backquote, which the shell runs, where a
// shell reads it as its script, and where no line ends it.
func withoutHeredocs(line string) string {
	lines := strings.Split(line, "\n")
	var out []string
	for i := 0; i < len(lines); i++ {
		out = append(out, lines[i])
		for _, m := range heredocStart.FindAllStringSubmatch(lines[i], -1) {
			dash, quoted, delim := m[1] != "", m[2] != "", m[3]
			n := slices.IndexFunc(lines[i+1:], func(l string) bool {
				if dash {
					l = strings.TrimLeft(l, "\t")
				}
				return l == delim
			})
			if n < 0 {
				break
			}
			body := lines[i+1 : i+1+n]
			text := strings.Join(body, "\n")
			if shellFed.MatchString(lines[i]) || (!quoted && (strings.Contains(text, "$(") || strings.Contains(text, "`"))) {
				out = append(out, body...)
			}
			i += n + 1
		}
	}
	return strings.Join(out, "\n")
}

// matchedLine is the first line of text that find holds on its own, or all
// of text where the match spans lines.
func matchedLine(text string, find func([]string) (string, bool)) string {
	for l := range strings.SplitSeq(text, "\n") {
		if _, ok := find([]string{strings.TrimSpace(l)}); ok {
			return strings.TrimSpace(l)
		}
	}
	return text
}
