package cause

import (
	"path"
	"strings"

	"github.com/birdtable/go-shell/shell/bash"

	"github.com/birdtable/skein/internal/domain/attribution/contract"
	"github.com/birdtable/skein/internal/kernel/names"
)

// The reader's bounds are the push gate's, so a line the gate reads is read
// here alike.
const (
	maxDepth = 8
	maxBytes = 256 << 10
)

// CLI is the cause of a step whose Bash line is line: the engine's under
// cli:<command> when one of the simple commands the line runs, read as a
// shell reads it by the reader the push gate uses, is skein, and the agent's work otherwise. Only the first
// skein command counts, so a pipeline or a list holding skein is one cli
// call. skein with no command is cli:skein, and ps is status's alias. A
// line the shell reader cannot read is work marked unread, never the
// engine's on a guess.
func CLI(line string) contract.Cause {
	cmds, err := bash.Commands(line, bash.Limits{Depth: maxDepth, Bytes: maxBytes})
	if err != nil {
		return contract.Cause{Kind: contract.KindWork, Unread: true}
	}
	for _, c := range cmds {
		if w := c.Words; len(w) > 0 && path.Base(w[0]) == names.Tool {
			return contract.Cause{Kind: contract.KindEngine, Ref: contract.RefCLI + command(w[1:])}
		}
	}
	return contract.Cause{Kind: contract.KindWork}
}

// command is the subcommand in a skein call's arguments: the first word
// that is not a flag, past the global flags that take a value.
func command(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			if i+1 < len(args) {
				return canonical(args[i+1])
			}
			return names.Tool
		case a == "--file" || a == "--project":
			i++ // the flag's value is the next word
		case strings.HasPrefix(a, "-"):
		default:
			return canonical(a)
		}
	}
	return names.Tool
}

func canonical(c string) string {
	if c == names.PS {
		return names.Status
	}
	return c
}
