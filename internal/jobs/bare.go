package jobs

// A shell whose script the hook can't see: one that reads a pipe, a file
// or the terminal. go-shell reads a -c script, a heredoc and a here-string
// in the shell's place, so a shell left reading its standard input may run
// anything.

import (
	"regexp"
	"strings"

	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/domain/roster"
)

// unseenShell is whether words, one simple command, is a shell that reads
// its script from its standard input: no -c, and either -s, no operand, or
// an operand that names standard input. A script file's name is none, and
// --version and --help run nothing.
func unseenShell(words []string) bool {
	name, words := gate.Shell(words)
	if name == "" {
		return false
	}
	i, stdin := 0, false
	for ; i < len(words); i++ {
		w := words[i]
		if w == "--" || w == "-" {
			i++
			break
		}
		if len(w) < 2 || (w[0] != '-' && w[0] != '+') {
			break
		}
		switch {
		case w == "--version" || w == "--help":
			return false
		case w == "--rcfile" || w == "--init-file" || w == "--emulate":
			i++
		case strings.HasPrefix(w, "--"):
		case w[0] == '-' && strings.Contains(w, "c"):
			return false
		default:
			stdin = stdin || (w[0] == '-' && strings.Contains(w, "s"))
			i += strings.Count(w, "o") + strings.Count(w, "O")
		}
	}
	return stdin || i >= len(words) || namesInput(words[i])
}

// namesInput is whether word, a shell's first operand, names its standard
// input. go-shell knows the names on every system: a shell given one reads
// a here-string as its script, so the here-string's command comes back in
// the shell's place.
func namesInput(word string) bool {
	line, err := shell.Quote(shell.POSIX, []string{"sh", "--", word})
	if err != nil {
		return false // no line carries it
	}
	cmds, err := gate.Commands(line + " <<<:")
	return err == nil && len(cmds) == 1 && len(cmds[0]) == 1 && cmds[0][0] == ":"
}

// lookup is `command -v name`, which runs nothing: go-shell takes command
// and its options off, leaving the name as if it ran.
var lookup = regexp.MustCompile(`\bcommand[ \t]+-p?[vV][ \t]+([^ \t\n;&|()<>]+)`)

// lookups counts the names line only looks up.
func lookups(line string) map[string]int {
	n := map[string]int{}
	for _, m := range lookup.FindAllStringSubmatch(line, -1) {
		n[m[1]]++
	}
	return n
}

// anyJob is the job a command that may run anything needs: of those that
// name commands and do not except words, the one with the fewest slots,
// the first by name on a tie.
func anyJob(jobs map[string]roster.Job, names, words []string) (string, bool) {
	got := ""
	for _, n := range names {
		if len(jobs[n].Commands) == 0 || excepted(jobs[n], words) || (got != "" && jobs[n].Slots >= jobs[got].Slots) {
			continue
		}
		got = n
	}
	return got, got != ""
}
