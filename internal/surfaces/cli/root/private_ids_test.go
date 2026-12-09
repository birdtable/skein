package root

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
)

// privateID is a register id (B-014, G-220, A-23), a bare issue number
// (#138) or the private repository's name: what a person reading the help
// cannot look up.
var privateID = regexp.MustCompile(`(?:^|[^A-Za-z0-9])(?:[BGA]-[0-9]{1,4}|#[0-9]{2,5})(?:[^A-Za-z0-9]|$)|skein-private`)

// exitNumber is an exit code a help text names ("exit 5", "exits 69"); its
// optional lead is the ending's word when the text names one ("refused, exit
// 5", "ends failed (exit 1)").
var exitNumber = regexp.MustCompile(`(?:(failed|usage|busy|not ready|refused)[\s,(]+)?\bexits?\s+([0-9]+)\b`)

// helpTexts is every text of the tree a person reads, named by where it is.
func helpTexts(c *cobra.Command) map[string]string {
	out := map[string]string{
		c.CommandPath() + ": Use": c.Use, c.CommandPath() + ": Short": c.Short,
		c.CommandPath() + ": Long": c.Long, c.CommandPath() + ": Example": c.Example,
	}
	c.Flags().VisitAll(func(f *pflag.Flag) { out[c.CommandPath()+": --"+f.Name+" usage"] = f.Usage })
	return out
}

// Every exit code a help text names is one skein ends on (kernel/ending),
// and the word beside it is that code's own: the old sysexits numbers, 64 to
// 78, are gone.
//
// What it costs when this fails: a script branches on a number the help
// promised and the command never returns.
func TestHelpNamesOnlyTheCodesSkeinEndsOn(t *testing.T) {
	t.Parallel()
	held := map[int]bool{}
	for _, k := range ending.Kinds() {
		if k.Name != ending.Declined {
			held[k.Code] = true
		}
	}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for where, text := range helpTexts(c) {
			for _, m := range exitNumber.FindAllStringSubmatch(text, -1) {
				n, _ := strconv.Atoi(m[2])
				switch {
				case !held[n]:
					t.Errorf("%s names exit %d, which no ending has", where, n)
				case m[1] != "" && ending.Code(strings.ToLower(m[1])) != n:
					t.Errorf("%s says %s is exit %d, and it is %d", where, m[1], n, ending.Code(m[1]))
				}
			}
		}
		for _, k := range c.Commands() {
			walk(k)
		}
	}
	walk(newRoot(names.Tool, ""))
}

// No command's help names a register id or the private repository: every
// Use, Short, Long, Example and flag usage of the tree, hidden commands and
// flags included.
//
// What it costs when this fails: a person running skein reads an id from a
// register they cannot open, and takes it for something they should look up.
func TestNoHelpNamesAPrivateID(t *testing.T) {
	t.Parallel()
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for what, text := range map[string]string{"Use": c.Use, "Short": c.Short, "Long": c.Long, "Example": c.Example} {
			for _, m := range privateID.FindAllString(text, -1) {
				t.Errorf("%s: %s names %q", c.CommandPath(), what, m)
			}
		}
		c.Flags().VisitAll(func(f *pflag.Flag) {
			for _, m := range privateID.FindAllString(f.Usage, -1) {
				t.Errorf("%s: --%s usage names %q", c.CommandPath(), f.Name, m)
			}
		})
		for _, k := range c.Commands() {
			walk(k)
		}
	}
	walk(newRoot(names.Tool, ""))
}
