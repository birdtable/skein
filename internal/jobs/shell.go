package jobs

// A run through the caller's shell: skein job runs a command's
// program itself, so a shell function or alias the caller's startup files
// define, such as an npm that sets a registry's token for npm alone, never
// runs under it. A job with shell = true, or a run with --shell, runs the
// command through the caller's $SHELL, interactive, which reads those files
// first.

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
)

// shellLine is what the interactive shell runs: the caller's PATH set
// again after its startup files, so the program a function calls is the
// one the caller's PATH finds, then argv as given. Argv rides as positional
// parameters and is never quoted into the line.
const shellLine = `PATH=$1; shift; "$@"`

// shLike are the shells read as sh reads a line: those whose -c line takes
// "$@" as above, and those the hook reads a script given on stdin to.
var shLike = []string{"sh", "bash", "zsh", "dash", "ksh", "rbash", "ash", "mksh"} //nolint:gochecknoglobals // a fixed list, read only

// Shell is the shell a run goes through: shell, $SHELL's value, checked,
// and an error saying why it can't be where it is unset, not a full path,
// or not a shell whose -c runs "$@".
func Shell(shell string) (string, error) {
	switch {
	case shell == "":
		return "", fmt.Errorf("SHELL is not set, so there is no shell to run the command through; run it without --shell, or set SHELL")
	case !filepath.IsAbs(shell):
		return "", fmt.Errorf("SHELL is %q, not a full path, so it is not run", shell)
	case !slices.Contains(shLike, filepath.Base(shell)):
		return "", fmt.Errorf("SHELL is %s, and skein runs a command only through a shell like sh (%v), whose -c runs \"$@\"", shell, shLike)
	}
	return shell, nil
}

// Prepared is DirOf for a run of the job named name, and the shell the run
// goes through where on (--shell) or the job's shell key asks for one:
// $SHELL, read through get and checked (Shell), "" where neither asks.
func Prepared(d paths.Dirs, name string, j machine.Job, on bool, get func(string) string) (dir, shell string, err error) {
	if on || j.Shell {
		if shell, err = Shell(get("SHELL")); err != nil {
			return "", "", err
		}
	}
	dir, err = DirOf(d, name, j)
	return dir, shell, err
}

// ShellArgv is argv run through shell, interactive, with path, the
// caller's PATH, set again before it runs; argv itself where shell is "".
// Job control is off (+m): the run's process group is not the terminal's,
// and an interactive shell with job control on stops itself there, waiting
// for a terminal a held run never gets.
func ShellArgv(shell, path string, argv []string) []string {
	if shell == "" {
		return argv
	}
	return append([]string{shell, "-i", "+m", "-c", shellLine, filepath.Base(shell), path}, argv...)
}

// ShellNote is skein job's line for a run through shell, which Hold says.
func ShellNote(shell string) string {
	return fmt.Sprintf("runs through %s -i +m, so the functions and aliases its startup files define apply; each run pays the shell's start", shell)
}

// ShellMark is what the slots' listing adds to a holder whose command runs
// through a shell: "" where its program runs itself.
func ShellMark(h Holder) string {
	if h.Shell == "" {
		return ""
	}
	return " (through " + h.Shell + " -i +m)"
}

// ShellJobs is doctor's line for each job of js with shell = true, by name.
func ShellJobs(js map[string]machine.Job) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(js)) {
		if js[name].Shell {
			out = append(out, fmt.Sprintf("%s: shell = true, so each command runs through the caller's $SHELL -i +m and its startup files' functions apply; each run pays the shell's start", name))
		}
	}
	return out
}
