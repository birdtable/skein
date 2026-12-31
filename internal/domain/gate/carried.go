package gate

import (
	"slices"

	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/go-shell/shell/bash"

	"github.com/birdtable/skein/internal/kernel/names"
)

// Read is bash.Commands of line as a guard judges it: each command that runs another it is given,
// a skein job, xargs or find, is followed by that one (handed.go), and the commands of each script
// the line writes to a shell's input stand last (fed.go). Commands leaves the wrapper whole, since
// the jobs matcher reads a skein job as a command that needs no job of its own.
func Read(line string) ([]bash.Command, error) {
	said, err := Said(line)
	return said.Commands, err
}

// Said is Read with the names and the options line sets (bash.Read), those of each command handed
// on among them.
func Said(line string) (bash.Line, error) { return read(line, 0) }

// Judged are Read's commands, each as Commands words one.
func Judged(line string) ([][]string, error) {
	cmds, err := Read(line)
	if err != nil {
		return nil, err
	}
	out := make([][]string, 0, len(cmds))
	for _, c := range cmds {
		out = append(out, Words(c.Words))
	}
	return out, nil
}

// read is Said, depth commands inside the line.
func read(line string, depth int) (bash.Line, error) {
	if depth > MaxDepth {
		return bash.Line{}, ErrUnparsed
	}
	said, err := bash.Read(line, bash.Limits{Depth: MaxDepth, Bytes: MaxCommand})
	if err != nil {
		return bash.Line{}, err
	}
	out := make([]bash.Command, 0, len(said.Commands))
	for _, c := range said.Commands {
		out = append(out, c)
		argvs, asWritten := handed(c.Words)
		for _, argv := range argvs {
			script, err := shell.Quote(shell.POSIX, argv)
			if err != nil {
				return bash.Line{}, ErrUnparsed
			}
			inner, err := read(script, depth+1)
			if err != nil {
				return bash.Line{}, err
			}
			for i := range inner.Commands {
				inner.Commands[i].Literal = inner.Commands[i].Literal && asWritten
			}
			out = append(out, inner.Commands...)
			said.Assignments = append(said.Assignments, inner.Assignments...)
			said.Options = append(said.Options, inner.Options...)
		}
	}
	for _, script := range fed(line) {
		inner, err := read(script, depth+1)
		if err != nil {
			return bash.Line{}, err
		}
		out = append(out, inner.Commands...)
		said.Assignments = append(said.Assignments, inner.Assignments...)
		said.Options = append(said.Options, inner.Options...)
	}
	said.Commands = out
	return said, nil
}

// isSkein is whether word names skein, by any command name it can mean.
func isSkein(word string) bool {
	return slices.ContainsFunc(proc.CommandNames(word), func(name string) bool { return Program(name) == names.Tool })
}

// jobArgv is the command a skein job line runs, nil for any other command. A program the shell works
// out is taken for skein where the words after it are a job's, as in $SKEIN job a -- git push.
func jobArgv(words []string) []string {
	if len(words) < 2 || !isSkein(words[0]) && !expands(words[0]) {
		return nil
	}
	rest := names.Unflagged(words[1:])
	i := slices.Index(rest, "--")
	if i < 0 || rest[0] != names.Job {
		return nil
	}
	return rest[i+1:]
}
