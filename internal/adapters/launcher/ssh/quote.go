package ssh

import "strings"

// ssh sends the remote command as one string, and the remote machine's
// shell splits it into words again. So each word skein means is quoted
// here, once, by one fixed rule, and the line is one argument of ssh's argv:
// an agent's name with a space, a format with a # or a tab, or a word with a
// quote in it reaches the remote tmux as the one word it was.

// safe is the bytes a word may hold and go bare: none of them means
// anything to a POSIX shell, nor to zsh, a Mac's login shell, which reads a
// leading = as a command's path (so tmux's exact target, =acme_hub, is
// quoted).
const safe = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789@+:,./_-"

// Quote is word as a POSIX shell reads it back: bare where every byte is
// safe, else in single quotes, with each single quote in it closed, escaped
// with a backslash and opened again. The empty word is two single quotes.
func Quote(word string) string {
	if word != "" && strings.Trim(word, safe) == "" {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// Line is argv as one remote command line: each word quoted, joined by
// spaces.
func Line(argv []string) string {
	q := make([]string, len(argv))
	for i, w := range argv {
		q[i] = Quote(w)
	}
	return strings.Join(q, " ")
}
