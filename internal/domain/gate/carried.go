package gate

import (
	"slices"

	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/go-shell/shell/bash"

	"github.com/birdtable/skein/internal/kernel/names"
)

// Read is bash.Commands of line as a guard judges it: each skein job line is followed by the
// commands after its --, which skein runs. Commands leaves the wrapper whole, since the jobs
// matcher reads it as a command that needs no job of its own.
func Read(line string) ([]bash.Command, error) { return read(line, 0) }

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

// read is Read, depth skein jobs inside the line.
func read(line string, depth int) ([]bash.Command, error) {
	if depth > MaxDepth {
		return nil, ErrUnparsed
	}
	cmds, err := bash.Commands(line, bash.Limits{Depth: MaxDepth, Bytes: MaxCommand})
	if err != nil {
		return nil, err
	}
	out := make([]bash.Command, 0, len(cmds))
	for _, c := range cmds {
		out = append(out, c)
		argv := jobArgv(c.Words)
		if len(argv) == 0 {
			continue
		}
		script, err := shell.Quote(shell.POSIX, argv)
		if err != nil {
			return nil, ErrUnparsed
		}
		inner, err := read(script, depth+1)
		if err != nil {
			return nil, err
		}
		out = append(out, inner...)
	}
	return out, nil
}

// isSkein is whether word names skein, by any command name it can mean.
func isSkein(word string) bool {
	return slices.ContainsFunc(proc.CommandNames(word), func(name string) bool { return Program(name) == names.Tool })
}

// jobArgv is the command a skein job line runs, nil for any other command.
func jobArgv(words []string) []string {
	if len(words) < 2 || !isSkein(words[0]) {
		return nil
	}
	rest := names.Unflagged(words[1:])
	i := slices.Index(rest, "--")
	if i < 0 || rest[0] != names.Job {
		return nil
	}
	return rest[i+1:]
}
