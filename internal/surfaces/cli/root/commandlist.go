package root

import (
	"cmp"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/surfaces/tui"
)

// commandList is every command a person can type, read off the tree, for the
// app's Every command: help's groups in its order, a noun's verbs under it.
func commandList(root *cobra.Command) []tui.Command {
	var out []tui.Command
	var add func(c *cobra.Command)
	add = func(c *cobra.Command) {
		if c.Hidden || c.Name() == "help" {
			return
		}
		out = append(out, tui.Command{Name: strings.TrimPrefix(c.CommandPath(), root.Name()+" "), Does: c.Short})
		subs := slices.Clone(c.Commands())
		slices.SortStableFunc(subs, func(a, z *cobra.Command) int { return cmp.Compare(verbRank(a.Name()), verbRank(z.Name())) })
		for _, sub := range subs {
			add(sub)
		}
	}
	for _, g := range root.Groups() {
		if len(out) > 0 {
			out = append(out, tui.Command{})
		}
		out = append(out, tui.Command{Name: strings.ToUpper(g.Title[:1]) + g.Title[1:]})
		for _, c := range root.Commands() {
			if c.GroupID == g.ID {
				add(c)
			}
		}
	}
	return out
}
