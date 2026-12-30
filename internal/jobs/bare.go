package jobs

// A shell whose script the hook can't see: one that reads a pipe, a file
// or the terminal. go-shell reads a -c script, a heredoc and a here-string
// in the shell's place, so a shell left reading its standard input may run
// anything.

import (
	"regexp"
	"slices"

	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/domain/roster"
)

// probe is the command unseenShell's here-string holds: a word no script
// writes, since a -c script's own commands are read beside it.
const probe = "skein-reads-its-standard-input"

// unseenShell is whether words, one simple command, is a shell that reads its
// script from its standard input, or may. go-shell knows each shell's options
// and the names of that input on every system: it gives a here-string's command
// in the place of a shell that reads it. A script file's name reads none, and
// --version and --help run nothing.
func unseenShell(words []string) bool {
	name, args := gate.Shell(words)
	if name == "" || (len(args) > 0 && (args[0] == "--version" || args[0] == "--help")) {
		return false
	}
	line, err := shell.Quote(shell.POSIX, words)
	if err != nil {
		return false // no line carries it
	}
	cmds, err := gate.Commands(line + " <<<" + probe)
	return err != nil || slices.ContainsFunc(cmds, func(c []string) bool { return len(c) == 1 && c[0] == probe })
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
