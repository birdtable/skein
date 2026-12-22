package gate

import (
	"path"
	"strings"
)

// A rule's flag pattern, as -n, --no-verify or --no-verify=*, is matched against the words a
// command reads as options, never against a word it reads as a value or an argument. A word is
// an option when it opens with a dash and, in git, comes before the first --; any other program
// may hand what follows -- to a child that reads it as a flag (npm run x -- --force), so there a
// dash word after -- stays an option, held closed (R9). In git commit, an option word is not
// the value of the flag before it (-m's message, --file's path), so a message that quotes a flag,
// or opens with a dash, is never the flag. Within an option word, a short flag is read in a
// cluster of short flags (-nm holds -n and -m), a long flag's --flag=value is the flag with its
// value, and in git a long flag's unique abbreviation is the flag, as git's own option parser
// reads one (--no-verif is --no-verify).

// argv is one simple command's words, with which of them it reads as options.
type argv struct {
	words  []string
	opts   []bool
	git    bool // the program is git, whose long options are read as its option parser reads them
	commit bool // git commit, whose short flags and values are read from its own tables
}

// readArgv reads words as the command reads its options.
func readArgv(words []string) argv {
	a := argv{words: words, opts: make([]bool, len(words))}
	a.git = len(words) > 0 && words[0] == gitCmd
	a.commit = a.git && len(words) > 1 && words[1] == "commit"
	value := false
	for i := 1; i < len(words); i++ {
		w := words[i]
		switch {
		case value:
			value = false
		case w == "--" && a.git:
			return a
		case len(w) >= 2 && w[0] == '-':
			a.opts[i] = true
			value = a.commit && commitTakesNext(w)
		}
	}
	return a
}

// match is whether pat matches the words from i on.
func (a argv) match(pat []string, i int) bool {
	if len(pat) == 0 {
		return i == len(a.words)
	}
	if pat[0] == "*" {
		for j := i; j <= len(a.words); j++ {
			if a.match(pat[1:], j) {
				return true
			}
		}
		return false
	}
	if i == len(a.words) {
		return false
	}
	if isFlag(pat[0]) {
		return a.opts[i] && a.flag(pat[0], a.words[i]) && a.match(pat[1:], i+1)
	}
	want, word := pat[0], a.words[i]
	if i == 0 { // the program
		want, word = strings.ToLower(want), strings.ToLower(word)
	}
	if ok, err := path.Match(want, word); err != nil || !ok {
		return false
	}
	return a.match(pat[1:], i+1)
}

// isFlag is whether a pattern word is a flag: a dash and more, never -- itself.
func isFlag(p string) bool {
	return len(p) >= 2 && p[0] == '-' && p != "--"
}

// flag is whether the option word w holds the flag pattern p.
func (a argv) flag(p, w string) bool {
	switch {
	case strings.ContainsAny(p, "*?[="):
		ok, err := path.Match(p, w)
		return err == nil && ok
	case p[1] != '-' && len(p) == 2 && isLetter(p[1]):
		if a.commit {
			return commitFlag(p[1], w)
		}
		return w[1] != '-' && strings.IndexByte(w[1:], p[1]) >= 0
	case p[1] != '-':
		return p == w
	}
	name, _, _ := strings.Cut(w, "=")
	if name == p {
		return true
	}
	// git's option parser takes a unique prefix of a long option as that option and refuses
	// one that is not unique, so a prefix of the pattern's flag is the flag or a refused line.
	return a.git && len(name) > 2 && name[1] == '-' && strings.HasPrefix(p, name)
}

func isLetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// commitTakesNext is whether the git commit option word w takes the next word as its value: a
// cluster whose last letter read takes a value, as -m or -am, or a long option that takes one,
// written whole and without =, as --message.
func commitTakesNext(w string) bool {
	if w[1] == '-' {
		return !strings.Contains(w, "=") && commitLong[w[2:]]
	}
	return endsInValue(w)
}

// endsInValue is whether a cluster's last letter read is one that takes a
// value with nothing attached: its value is the next word.
func endsInValue(word string) bool {
	for i := 1; i < len(word); i++ {
		value, known := commitShort[word[i]]
		if !known {
			return false
		}
		if value {
			return i == len(word)-1
		}
	}
	return false
}

// commitFlag is whether git commit reads the short flag f in word, a
// cluster of short flags such as -anm, read as git reads one, left to
// right: f before any letter that takes a value is f, and the rest of the
// word after a value-taking letter is its value, so -mn is a message "n"
// and -uno an untracked mode. A letter git commit does not know ends the
// reading as f: what the cluster holds after it is not known, so the gate
// holds it, closed (R9).
func commitFlag(f byte, word string) bool {
	if len(word) < 2 || word[0] != '-' || word[1] == '-' {
		return false
	}
	for i := 1; i < len(word); i++ {
		c := word[i]
		if c == f {
			return true
		}
		value, known := commitShort[c]
		if !known {
			return true
		}
		if value {
			return false
		}
	}
	return false
}
