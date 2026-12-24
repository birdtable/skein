package root

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// As root every command but the hook is refused before it reads or
// writes anything, refused with R6's reason; the hook answers root itself
// (TestTheHookUnderRoot). As any other user the same commands run.
//
// What it costs when this fails: `sudo skein fleet start --apply` starts a fleet
// whose state, plugin and worktrees root owns (the live matrix's N-12).
func TestEveryCommandRefusesRoot(t *testing.T) {
	ownRun(t)
	t.Chdir(t.TempDir())
	was := cmd.Root
	t.Cleanup(func() { cmd.Root = was })
	cmd.Root = func() bool { return true }
	var leaves []*cobra.Command
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Hidden || sub.Name() == "help" || sub.Name() == "completion" {
				continue
			}
			if sub.Name() == names.Hook {
				continue
			}
			leaves = append(leaves, sub)
			walk(sub)
		}
	}
	walk(newRoot("", ""))
	leaves = append(leaves, newRoot("", ""))
	for _, c := range leaves {
		path := strings.Fields(strings.TrimPrefix(c.CommandPath(), names.Tool))
		args := append(slices.Clone(path), "x", "y")
		for _, f := range []string{"kind", "as"} {
			if c.Flags().Lookup(f) != nil {
				args = append(args, "--"+f, "builder")
			}
		}
		for n := len(path); n <= len(args); n++ {
			if c.ValidateArgs(args[len(path):n]) == nil {
				args = append(args[:n:n], args[len(path)+2:]...)
				break
			}
		}
		ui.Died.Store(nil)
		r := newRoot("", "")
		ran := false
		var stub func(c *cobra.Command)
		stub = func(c *cobra.Command) {
			c.RunE = func(*cobra.Command, []string) error { ran = true; return nil }
			for _, sub := range c.Commands() {
				stub(sub)
			}
		}
		stub(r)
		r.SetArgs(args)
		r.SetOut(&strings.Builder{})
		err := r.Execute()
		if ran {
			t.Errorf("skein %s ran as root", strings.Join(args, " "))
		}
		said := ""
		if d := ui.Died.Load(); d != nil {
			said = d.What()
		}
		if got := exitFor(err); got != ending.Code(ending.Refused) || !strings.Contains(said, "never runs as root (R6)") {
			t.Errorf("skein %s as root: exit %d, said %q", strings.Join(args, " "), got, said)
		}
	}
	cmd.Root = func() bool { return false }
	r := newRoot("", "")
	r.SetArgs([]string{names.Version, "--json"})
	if err := r.Execute(); err != nil {
		t.Errorf("version as a user: %v", err)
	}
}
