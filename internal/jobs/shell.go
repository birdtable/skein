package jobs

// A run through the caller's shell: skein job runs a command's
// program itself, so a shell function the caller's startup files define,
// such as an npm that sets a registry's token for npm alone, never runs
// under it. A job with shell = true, or a run with --shell, runs the
// command through the caller's $SHELL, interactive, which reads those files
// first. Their functions apply. Their aliases do not: a shell expands an
// alias as it reads a line, and the command is handed to it as parameters.

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/retired"
)

// shellLine is what the interactive shell runs: the caller's PATH set
// again after its startup files, so the program a function calls is the
// one the caller's PATH finds, then argv as given. Argv rides as positional
// parameters and is never quoted into the line.
const shellLine = `PATH=$1; shift; "$@"`

// Shell is the shell a run goes through: shell, $SHELL's value, checked,
// and an error saying why it can't be where it is unset, not a full path,
// a Windows program (--shell is not offered there), or not a shell whose -c
// runs "$@", as each of gate.Shells does.
func Shell(shell string) (string, error) {
	switch {
	case shell == "":
		return "", fmt.Errorf("SHELL is not set, so there is no shell to run the command through; run it without --shell, or set SHELL")
	case !filepath.IsAbs(shell):
		return "", fmt.Errorf("SHELL is %q, not a full path, so it is not run", shell)
	case strings.EqualFold(filepath.Ext(shell), retired.ProgramEnd):
		return "", fmt.Errorf("SHELL is %s, and --shell, or shell = true on a job, is not offered on Windows; put the command in a script, and give skein job that", shell)
	case !slices.Contains(gate.Shells(), filepath.Base(shell)):
		return "", fmt.Errorf("SHELL is %s, and skein runs a command only through a shell like sh (%v), whose -c runs \"$@\"", shell, gate.Shells())
	}
	return shell, nil
}

// Prepared is DirOf for a run of the job named name, and the shell the run
// goes through where on (--shell) or the job's shell key asks for one:
// $SHELL, read through get and checked (Shell), "" where neither asks.
func Prepared(d paths.Dirs, name string, j roster.Job, on bool, get func(string) string) (dir, shell string, err error) {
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
	return fmt.Sprintf("runs through %s -i +m, so the functions its startup files define apply, and their aliases do not (write one as a function); each run pays the shell's start", shell)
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
func ShellJobs(js map[string]roster.Job) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(js)) {
		if js[name].Shell {
			out = append(out, fmt.Sprintf("%s: shell = true, so each command runs through the caller's $SHELL -i +m and its startup files' functions apply; each run pays the shell's start", name))
		}
	}
	return out
}
