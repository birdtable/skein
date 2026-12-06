package cmd

import (
	"strings"

	"github.com/birdtable/go-console/shell"
)

// pasteLine is argvs as one line a person pastes, each quoted by
// go-console's shell.Quote and joined by &&, or words when one holds what no
// shell line carries, a newline or a rune that does not show: then the step
// is said, never a line to paste (#3522).
func pasteLine(words string, argvs ...[]string) string {
	lines := make([]string, len(argvs))
	for i, argv := range argvs {
		line, err := shell.Quote(shell.POSIX, argv)
		if err != nil {
			return words
		}
		lines[i] = line
	}
	return strings.Join(lines, " && ")
}
