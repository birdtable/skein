package root

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/birdtable/skein/internal/kernel/names"
)

// No command's help says a word names.Words keeps out of it: every Short, Long,
// Example and flag usage of the tree, hidden ones included. A word gone from
// everything people read is refused here too.
//
// What it costs when this fails: a person reads "ledger" or "a watch" in the
// help, and no command and no page calls anything that.
func TestNoHelpSaysAWordKeptOutOfIt(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	refused := names.Said(names.OffHelp, names.Internal, names.Retired)
	for _, s := range []string{"the Ledger's lines", "held\ndown", "a watch tells"} {
		if !refused.MatchString(s) {
			t.Errorf("%q passes", s)
		}
	}
	for _, s := range []string{"every note held for the agent", "since when it is down", "a test runner's watch mode"} {
		if refused.MatchString(s) {
			t.Errorf("%q is refused", s)
		}
	}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for what, text := range map[string]string{"Short": c.Short, "Long": c.Long, "Example": c.Example} {
			for _, m := range refused.FindAllString(text, -1) {
				t.Errorf("%s: %s says %q", c.CommandPath(), what, m)
			}
		}
		c.Flags().VisitAll(func(f *pflag.Flag) {
			for _, m := range refused.FindAllString(f.Usage, -1) {
				t.Errorf("%s: --%s says %q", c.CommandPath(), f.Name, m)
			}
		})
		for _, k := range c.Commands() {
			walk(k)
		}
	}
	walk(newRoot(names.Tool, ""))
}
