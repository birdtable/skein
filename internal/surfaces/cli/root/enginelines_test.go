package root

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
)

// The command that the not-up lines tell a person to type is one the tree
// runs: each word past the tool's name finds a command, and the last is
// the Engine's start, not a parent's help.
//
// What it costs when this fails: a refused tool call, or status with the
// Engine down, sends a person to a command that does not exist, and skein
// stays down.
func TestTheNotUpLinesNameARealCommand(t *testing.T) { //nolint:paralleltest // newRoot sets the package's rerun, which other tests read
	words := strings.Fields(reasons.StartEngine())
	if len(words) < 2 || words[0] != names.Tool {
		t.Fatalf("%q is not a %s command", reasons.StartEngine(), names.Tool)
	}
	tree := newRoot("", "")
	c, rest, err := tree.Find(words[1:])
	if err != nil || len(rest) != 0 || c.CommandPath() != reasons.StartEngine() || c.RunE == nil && c.Run == nil {
		t.Fatalf("%q finds %q (args %v, %v), not a command that runs", reasons.StartEngine(), c.CommandPath(), rest, err)
	}
	for _, line := range []string{reasons.NotUp(), reasons.StartIt()} {
		if !strings.HasSuffix(line, reasons.StartEngine()) {
			t.Errorf("%q does not end with the command that starts the Engine", line)
		}
	}
}
