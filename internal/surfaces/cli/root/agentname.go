package root

// The verbs of one agent, each a usage error where its name was left out or
// is empty: a dropped name is never read as the whole fleet.

import (
	"errors"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// namesAgent is every verb that needs an agent's name, by path, with the
// command that does the same to the whole fleet, "" where there is none.
func namesAgent() map[string]string {
	return map[string]string{
		names.Start: names.Up, names.Stop: names.Down, names.Park: "", names.Open: "", names.Send: "",
		names.Remove: "", names.Rename: "", names.Show: "", names.Diff: "", names.Floor: "",
	}
}

// wireAgentNames has each of namesAgent's verbs under root ask for its name
// before its own argument rule, on the reason no_name.
func wireAgentNames(root *cobra.Command) {
	for path, whole := range namesAgent() {
		c, _, err := root.Find(names.Argv(path))
		if err != nil || c.Args == nil {
			continue // a verb the tree lacks is TestAVerbOfOneAgentNeedsItsName's to find
		}
		rule := c.Args
		c.Args = func(c *cobra.Command, a []string) error {
			if why := noName(c, whole, a); why != "" {
				ui.Cause.Store(reasons.CauseNoName)
				return errors.New(c.CommandPath() + ": " + why)
			}
			return rule(c, a)
		}
	}
}

// noName is why c's arguments a name no agent, "" where they do. whole is the
// verb's command for the whole fleet, "" for none.
func noName(c *cobra.Command, whole string, a []string) string {
	blank := func(s string) bool { return strings.TrimSpace(s) == "" }
	if team := c.Flags().Lookup("team"); team != nil && team.Changed {
		if blank(team.Value.String()) {
			return "the team's name is empty. Name one."
		}
		if len(a) == 0 { // the team is what it names
			return ""
		}
	}
	switch path := pathOf(c); {
	case len(a) == 0 && whole != "":
		return "name an agent. The whole fleet is: " + names.Tool + " " + whole
	case len(a) == 0:
		return "name an agent"
	case blank(a[0]), slices.Contains([]string{names.Start, names.Stop, names.Park}, path) && slices.ContainsFunc(a, blank):
		return "the agent's name is empty. Name one."
	case path == names.Rename && len(a) > 1 && blank(a[1]):
		return "the new name is empty. Name one."
	}
	return ""
}
