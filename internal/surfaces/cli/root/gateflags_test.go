package root

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/birdtable/skein/internal/domain/gate"
)

// Every flag every command takes, put before the noun or the verb, leaves a
// gate and a deny row reading the line as they read it without the flag.
//
// What it costs when this fails: a flag added to the tree changes what the
// guards see of a command line.
func TestEveryGlobalFlagLeavesTheGuardsReadingTheCommand(t *testing.T) {
	t.Parallel()
	tree := &cobra.Command{Use: "skein"}
	globalFlags(tree)
	var flags []string
	tree.PersistentFlags().VisitAll(func(f *pflag.Flag) {
		value := ""
		if f.Value.Type() != "bool" {
			value = " x"
		}
		flags = append(flags, "--"+f.Name+value)
		if value != "" {
			flags = append(flags, "--"+f.Name+"=x")
		}
		if f.Shorthand != "" {
			flags = append(flags, "-"+f.Shorthand+value)
		}
	})
	for _, flag := range append(flags, "-h", "-qy") {
		for line, rule := range map[string]string{
			"skein " + flag + " job p -- git push o x":              "git push *",
			"skein " + flag + " job p -- go vet -h":                 "go vet *",
			"skein " + flag + " agent stop builder":                 "skein agent stop *",
			"skein agent " + flag + " stop builder":                 "skein agent stop *",
			"/acme/tools/skein.cmd " + flag + " agent stop builder": "skein agent stop *",
		} {
			if got, _, err := gate.Gated([]string{rule}, line); err != nil || got != rule {
				t.Errorf("%q: rule %q, err %v, want held by %q", line, got, err, rule)
			}
		}
	}
}
