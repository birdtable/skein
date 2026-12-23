package root

import (
	"slices"
	"testing"

	"github.com/spf13/cobra"
)

// The app's Every command lists each command a person can type, once, with what
// it does, and none that help hides: a program's own and the renamed ones.
//
// What it costs when this fails: a command is there and nobody finds it, or the
// list offers one that only refuses.
func TestEveryCommandIsListedOnce(t *testing.T) {
	t.Parallel()
	root := newRoot("", "")
	var listed []string
	for _, c := range commandList(root) {
		if c.Does != "" {
			listed = append(listed, "skein "+c.Name)
		}
	}
	var want []string
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if !hiddenAt(sub) && sub.Name() != "help" {
				want = append(want, sub.CommandPath())
			}
			walk(sub)
		}
	}
	walk(root)
	slices.Sort(listed)
	slices.Sort(want)
	if !slices.Equal(listed, want) {
		t.Errorf("Every command lists\n%q, not\n%q", listed, want)
	}
	if first := commandList(root)[0]; first.Name != "Commands" || first.Does != "" {
		t.Errorf("the list opens on %+v, not on its first group's head", first)
	}
}
