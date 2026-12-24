package root

import (
	"testing"

	"github.com/spf13/cobra"
)

// helpLineMax is the longest one line of help a command has.
const helpLineMax = 60

// Every command a person sees says what it does in one short line, and the
// ones a program runs are not offered.
//
// What it costs when this fails: a list of verbs wraps into a paragraph, or
// help offers a person a command only skein types.
func TestHelpLinesAreShort(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	seen := 0
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Hidden || sub.Name() == "help" {
				continue
			}
			seen++
			if n := len([]rune(sub.Short)); n > helpLineMax {
				t.Errorf("%s's help line is %d long, over %d: %q", sub.CommandPath(), n, helpLineMax, sub.Short)
			}
			walk(sub)
		}
	}
	r := newRoot("", "")
	walk(r)
	if seen == 0 {
		t.Fatal("the tree shows no command, so this checked nothing")
	}
	for _, path := range [][]string{{"hook"}, {"forge"}, {"ci"}, {"proven"}, {"assign"}, {"warm"}} {
		c, _, err := r.Find(path)
		if err != nil || !c.Hidden {
			t.Errorf("skein %v is not hidden: %v", path, err)
		}
	}
}
