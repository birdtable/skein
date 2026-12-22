package gate

import (
	"slices"
	"strings"

	"github.com/birdtable/go-shell/shell"
	"github.com/birdtable/go-shell/shell/bash"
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

// jobArgv is the command a skein job line runs, nil for any other command.
func jobArgv(words []string) []string {
	w := Named(words)
	if len(w) < 2 || w[0][strings.LastIndexAny(w[0], `/\`)+1:] != "skein" || w[1] != "job" {
		return nil
	}
	i := slices.Index(w, "--")
	if i < 0 {
		return nil
	}
	return w[i+1:]
}
