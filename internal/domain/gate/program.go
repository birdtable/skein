package gate

import (
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/retired"
)

// Program is the name of the program word names, as go-shell knows a wrapper or a shell: what
// follows the last /, \ or :, without the dots and spaces it ends in and then without one .exe, in
// small letters. A Windows or a Mac's disk finds the program by any of these.
func Program(word string) string {
	name := strings.TrimRight(word[strings.LastIndexAny(word, `/\:`)+1:], ". ")
	return strings.TrimSuffix(strings.ToLower(name), retired.ProgramEnd)
}

// Shells are the shells whose script go-shell reads as Bash.
func Shells() []string {
	return []string{"sh", "bash", "zsh", "dash", "ksh", "rbash", "ash", "mksh"}
}

// Shell is the word of words that names the shell they run, busybox's applet among them, and the
// arguments after it, "" where they run none.
func Shell(words []string) (name string, args []string) {
	if len(words) > 1 && Program(words[0]) == "busybox" {
		words = words[1:]
	}
	if len(words) == 0 || !slices.Contains(Shells(), Program(words[0])) {
		return "", nil
	}
	return words[0], words[1:]
}
